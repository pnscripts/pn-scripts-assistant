package brain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/inroot"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/otherprograms"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/redact"
	"pn-scripts-assistant/internal/brain/skills"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tasks"
	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/brain/vault"
	"pn-scripts-assistant/internal/business/approve"
	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/office"
	"pn-scripts-assistant/internal/business/seat"
	"pn-scripts-assistant/internal/protocol"
)

/*
 * The office (2.0.0, PN Scripts Assistant Business).
 *
 * An office is a folder its people share (a network share, a synced
 * folder, a stick) with a signed list of who is in it, the rules its
 * administrator set, a library of documents and skills, requests for an
 * approval and a log. Packages internal/business/... hold all of that and
 * know nothing of this program; this file is where the program meets
 * them, and the only place the core asks anything of an office.
 *
 * What an office changes here, and only while this computer is a seat of
 * one whose licence runs:
 *
 *   - its rules are read by the model after the person's own;
 *   - the groups of tools it switched off are off, hidden and refused;
 *   - with "private only", nothing leaves this computer for a model;
 *   - its shared documents are learned and its shared skills offered;
 *   - a call under one of its approval rules waits for somebody else;
 *   - when it keeps a log, what the assistant does is written into it.
 *
 * With no office none of this runs: no file, no timer, no look anywhere
 * (the keeper answers from one flag), and everything the program did
 * before it does the same way. Nothing here contacts anybody.
 */

// officeSealer keeps the office's state the way the brain keeps its
// personal files: sealed when the brain is.
type officeSealer struct{}

func (officeSealer) Read(path string) ([]byte, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}

	if !vault.IsSealed(raw) {
		return raw, false, nil
	}

	plain, err := vault.ReadFile(path)

	return plain, true, err
}

func (officeSealer) Write(path string, plain []byte) error {
	account.Guard(path)

	return vault.WriteFile(path, plain, 0o600)
}

func (officeSealer) Sealing() bool { return vault.Active() != nil }

// officeSide is what the brain keeps about its office between two looks.
type officeSide struct {
	// wake starts a round now; touched is when a page last asked about
	// the office, which is when the rounds are a minute apart.
	wakeOnce sync.Once
	wake     chan struct{}
	touched  atomic.Int64

	// applied is what of the office the tools and the privacy were last
	// set by, as one text; round guards a round.
	applied atomic.Pointer[string]
	round   sync.Mutex
	rounds  atomic.Int64

	// forced is whether the office keeps this computer private now.
	forced atomic.Bool

	/*
	 * What a round starts and does not hold its lock for: a call the
	 * office approved (it runs for as long as its tool does), and the
	 * bringing over of the library (a large file over a slow share).
	 * carrying are the calls being carried out now, by invocation; mirror
	 * and flush let one of each be at work.
	 */
	carrying sync.Map
	mirror   sync.Mutex

	// mirrorAgain is that another look at the library was asked for.
	mirrorAgain atomic.Bool

	flush sync.Mutex

	// opened counts, across rounds, the documents that are back and were
	// slow to open for nothing (giveBackOffice).
	opened openTries
}

// newOffice is the keeper of this brain's place in an office.
func newOffice(root string, db *store.DB) *seat.Keeper {
	k := seat.New(root, officeSealer{})

	k.Secret = func(text string) { redact.Add(text) }
	k.Mkdir = func(dir string) error { return inroot.MkdirAll(root, dir, 0o700) }
	k.Protected = officeMayNotBe
	k.Leads = protect.Leads

	// That this brain is a seat of an office is said a second time in
	// the store, so deleting the office's file sheds nothing (seat,
	// marker.go).
	if db != nil {
		k.Marker = officeMarker{db}
	}

	return k
}

// officeMarker keeps the keeper's marker in the brain's store.
type officeMarker struct{ db *store.DB }

func (m officeMarker) Load() ([]byte, error) { return m.db.OfficeMarker() }
func (m officeMarker) Put(raw []byte) error  { return m.db.SetOfficeMarker(raw) }

/*
 * officeMayNotBe is whether a folder (where it really is) may not be an
 * office's: a place this program protects (keys, passwords, a browser's
 * profile), or a folder of any assistant's brain, this one's or another's.
 * An office's folder gets office.json and four folders written into it,
 * and every seat reads what is in it.
 */
func officeMayNotBe(real string) bool {
	if protect.IsSensitive(real) || protect.IsSensitive(filepath.Join(real, "office.json")) {
		return true
	}

	for at := real; ; {
		if _, err := os.Lstat(filepath.Join(at, paths.Marker)); err == nil {
			return true
		}

		up := filepath.Dir(at)
		if up == at {
			return false
		}

		at = up
	}
}

func (b *Brain) officeWake() chan struct{} {
	b.office.wakeOnce.Do(func() { b.office.wake = make(chan struct{}, 1) })

	return b.office.wake
}

// wakeOffice starts a round of the office now, when one is not running.
func (b *Brain) wakeOffice() {
	select {
	case b.officeWake() <- struct{}{}:
	default:
	}
}

// OfficeTouched is told that a page is looking at the office: for the
// next few minutes the rounds are a minute apart.
func (b *Brain) OfficeTouched() { b.office.touched.Store(time.Now().UnixNano()) }

// The pace of the rounds: with a page open on the office, and without.
const (
	OfficeEvery       = time.Minute
	OfficeEveryAtRest = 5 * time.Minute
	officeWatched     = 3 * time.Minute
)

/*
 * keepOffice is the quiet loop of the office. With no office it sleeps on
 * a channel, with no timer at all, until this computer starts or joins
 * one; with one it does a round a minute while a page looks at the office
 * and one in five minutes otherwise, and never while an answer is being
 * made.
 */
func (b *Brain) keepOffice(ctx context.Context) {
	if b.Office == nil {
		return
	}

	wake := b.officeWake()

	for {
		// With no office and nothing still owed to the log of one that
		// was left, there is nothing to do and no timer.
		if !b.Office.Has() && !b.Office.Owes() {
			select {
			case <-ctx.Done():
				return
			case <-wake:
			}

			continue
		}

		if !progress.Answering() {
			b.officeRound(ctx, false)
		}

		every := OfficeEveryAtRest
		if time.Since(time.Unix(0, b.office.touched.Load())) < officeWatched {
			every = OfficeEvery
		}

		timer := time.NewTimer(every)

		select {
		case <-ctx.Done():
			timer.Stop()

			return
		case <-wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// OfficeRounds is how many rounds the office's loop has done: none, ever,
// on a computer in no office.
func (b *Brain) OfficeRounds() int64 { return b.office.rounds.Load() }

/*
 * OfficeRound is one round: look at the folder and believe its manifest
 * or not, apply what changed, bring the library over, write the requests
 * and the log lines that waited, and carry out or end the calls whose
 * request was decided. Every failure in it is a state the page says
 * (away, held), never an error to anybody.
 */
func (b *Brain) OfficeRound(ctx context.Context) { b.officeRound(ctx, true) }

/*
 * officeRound is a round. Two parts: the short one under the round's
 * lock (look, apply, see what was decided, write the log), and what may
 * take as long as it takes, started by the round and done outside its
 * lock: the calls the office approved, and the bringing over of the
 * library. A tool that runs for a minute, or a 50 MB document coming
 * over a slow share, holds up no look at the folder, no other request
 * and no page. The loop does not wait for that part (wait false); a
 * caller that wants the whole round done does.
 */
func (b *Brain) officeRound(ctx context.Context, wait bool) {
	if b.Office == nil {
		return
	}

	if !b.Office.Has() {
		// In no office, and something is still to be said in the log of
		// one that was left while its folder was away: nothing else.
		if b.Office.Owes() {
			b.office.round.Lock()
			b.Office.SayOwed()
			b.office.round.Unlock()
		}

		return
	}

	b.office.round.Lock()

	b.office.rounds.Add(1)

	b.Office.Refresh()
	b.applyOffice()

	approved := b.settleOffice(ctx)

	b.flushOfficeLog()

	// Counted in the same round, for the status and the page's badge: what
	// of others waits for this computer's person. Not asked of a folder
	// that has just been found away: the last count stands.
	if b.Office.Status().Reach == "reachable" {
		_, _ = b.Office.WaitingForMe()
	}

	b.office.round.Unlock()

	rest := func() {
		for _, carryOut := range approved {
			carryOut()
		}

		// What was carried out is in the log in the same round.
		if len(approved) > 0 {
			b.flushOfficeLog()
		}

		// What has just come over is read now: it does not wait for the
		// reading under way, nor anybody here for it (documents.go).
		if b.mirrorOffice() {
			b.readDelivered()
		}
	}

	if wait {
		rest()

		return
	}

	go rest()
}

/*
 * What of the office applies, as the tools and the privacy read it.
 */

// officeApplied is what of the office applies here now, or nil.
func (b *Brain) officeApplied() *seat.Applied {
	if b.Office == nil || !b.Office.Has() {
		return nil
	}

	return b.Office.Applied()
}

// officeGroupsOff are the groups of tools the office switched off.
func (b *Brain) officeGroupsOff() []string {
	if a := b.officeApplied(); a != nil {
		return a.Rules.GroupsOff
	}

	return nil
}

// OfficeKeepsPrivate is whether the office keeps this computer private.
func (b *Brain) OfficeKeepsPrivate() bool {
	a := b.officeApplied()

	return a != nil && a.Rules.PrivateOnly
}

/*
 * PrivacyInForce is the privacy mode this computer works under now, and
 * whether its office is why: private while the office keeps its
 * conversations on its computers, whatever the person's own setting says
 * (which is kept, and comes back when the office no longer says so).
 */
func (b *Brain) PrivacyInForce() (string, bool) {
	if b.OfficeKeepsPrivate() {
		return string(llm.ModePrivate), true
	}

	return string(llm.ParseMode(b.Settings().Privacy)), false
}

// IsOfficePlace is whether a folder is the office's shared documents in
// this brain: a place for as long as this computer is in the office, and
// not one its person renames or takes off the list.
func (b *Brain) IsOfficePlace(path string) bool {
	return b.Root != "" && filepath.Clean(path) == places.Office(b.Root)
}

/*
 * extrasNow is which groups of tools are on now: what the settings say
 * (extrasOn), less what the office switched off. The registry is told
 * this, and every path to a tool asks the registry, so a group the office
 * switched off is hidden and refused like one the person switched off.
 */
func (b *Brain) extrasNow(on []string) []string {
	off := b.officeGroupsOff()
	if len(off) == 0 {
		return on
	}

	out := make([]string, 0, len(on))

	for _, id := range on {
		if !tools.Listed(off, id) {
			out = append(out, id)
		}
	}

	return out
}

// officeMark is what of the office the tools and the privacy depend on.
func (b *Brain) officeMark() string {
	a := b.officeApplied()
	if a == nil {
		return ""
	}

	off := append([]string{}, a.Rules.GroupsOff...)
	sort.Strings(off)

	mark := "office:" + strings.Join(off, ",")
	if a.Rules.PrivateOnly {
		mark += ":private"
	}

	return mark
}

/*
 * applyOffice sets the tools and the privacy by what the office says now.
 * Called when anything about the office changed and at every round; it
 * does nothing when nothing changed.
 */
func (b *Brain) applyOffice() {
	if b.Office == nil {
		return
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.applyOfficeLocked()
}

func (b *Brain) applyOfficeLocked() {
	mark := b.officeMark()

	if was := b.office.applied.Load(); was != nil && *was == mark {
		return
	}

	b.office.applied.Store(&mark)

	if b.Agent != nil && b.Agent.Registry != nil {
		b.Agent.Registry.ApplyExtras(b.extrasNow(extrasOn(b.Cfg)))
	}

	// Private while the office says so, and back to the person's own
	// setting (which was never changed) when it does not.
	forced := b.OfficeKeepsPrivate()
	mode := llm.ParseMode(b.Cfg.Privacy)

	if forced {
		mode = llm.ModePrivate
	}

	b.office.forced.Store(forced)
	b.SetMode(mode)

	if b.Router != nil {
		b.Router.UseMode(mode)
	}
}

/*
 * officeInStep notices, at the start of a turn, that what the office says
 * changed by the clock alone (its licence ended at midnight) and applies
 * that before anything is offered. One comparison of two short texts when
 * nothing changed, and nothing at all with no office.
 */
func (b *Brain) officeInStep() {
	if b.Office == nil || (!b.Office.Has() && b.office.applied.Load() == nil) {
		return
	}

	mark := b.officeMark()

	if was := b.office.applied.Load(); was != nil && *was == mark {
		return
	}

	if b.mu.TryLock() {
		b.applyOfficeLocked()
		b.mu.Unlock()

		return
	}

	go b.applyOffice()
}

// ErrOfficePrivate refuses a privacy setting other than private while the
// office keeps its conversations on its computers.
var ErrOfficePrivate = seat.Refused(seat.PrivateOnly,
	"your office keeps conversations on this computer: only its administrator can change that, in the office's rules")

// OfficeRulesHeading is the one line the office's rules stand under.
const OfficeRulesHeading = "Rules of your user's office, set by its administrator. They hold beside your user's own rules, " +
	"for everything you plan and do here; where one stops what you were asked, say that it is a rule of the office:"

// OfficeRulesInPrompt is how much of a prompt the office's rules may take.
const OfficeRulesInPrompt = 2000

/*
 * officeRulesBlock is the office's rules as the model reads them, after
 * the person's own. Rules that do not fit are counted, never cut.
 */
func (b *Brain) officeRulesBlock(most int) string {
	b.officeInStep()

	a := b.officeApplied()
	if a == nil || len(a.Rules.Text) == 0 {
		return ""
	}

	if most <= 0 || most > OfficeRulesInPrompt {
		most = OfficeRulesInPrompt
	}

	var out strings.Builder

	out.WriteString(OfficeRulesHeading + "\n")

	left := 0

	for i, r := range a.Rules.Text {
		line := "- " + strings.Join(strings.Fields(r.Text), " ") + "\n"

		if utf8.RuneCountInString(out.String())+utf8.RuneCountInString(line) > most {
			left = len(a.Rules.Text) - i

			break
		}

		out.WriteString(line)
	}

	if left > 0 {
		out.WriteString("- (and " + itoa(left) + " more, on the Office page)\n")
	}

	return strings.TrimRight(out.String(), "\n")
}

func itoa(n int) string {
	raw, _ := json.Marshal(n)

	return string(raw)
}

// withOfficeRules puts the office's rules after the person's own.
func (b *Brain) withOfficeRules(own string, most int) string {
	theirs := b.officeRulesBlock(most)

	switch {
	case theirs == "":
		return own
	case own == "":
		return theirs
	}

	return own + "\n\n" + theirs
}

/*
 * The office's steps, as the window asks for them. Each applies what it
 * changed at once and starts a round.
 */

func (b *Brain) officeChanged() {
	b.applyOffice()
	b.wakeOffice()
}

/*
 * officeDeeds reads the record of what was done for the office's log.
 *
 * The joining notice says what that log holds: which tool, when, how it
 * ended and one short line. So a deed gives it three things and no more:
 * the name the tool runs by, how it ended, and the program's own sentence
 * about that tool (OfficeLogLine). What the call carried (its card, its
 * arguments, its result) is not read from the record at all.
 */
type officeDeeds struct {
	db  *store.DB
	reg *tools.Registry
}

// After gives up to limit deeds: the store reads at most a page at a
// time (DeedsAfter), so a larger limit (leaving, seat.MostWaiting) is
// read page after page.
func (d officeDeeds) After(id int64, limit int) ([]seat.Deed, error) {
	const page = 1000

	var out []seat.Deed

	for len(out) < limit {
		ask := min(page, limit-len(out))

		rows, err := d.db.DeedsAfter(id, ask)
		if err != nil {
			return nil, err
		}

		for _, r := range rows {
			what, line := OfficeLogLine(d.reg, r.Tool)

			out = append(out, seat.Deed{ID: r.ID, At: r.At, Tool: what, Outcome: officeOutcome(r.Outcome), Summary: line})
		}

		if len(rows) < ask {
			break
		}

		id = rows[len(rows)-1].ID
	}

	return out, nil
}

// CountAfter counts the deeds after id in one query (seat.DeedCounter).
func (d officeDeeds) CountAfter(id int64) (int, error) { return d.db.CountDeedsAfter(id) }

func (d officeDeeds) Latest() (int64, error) { return d.db.LatestDeed() }

func (b *Brain) officeDeeds() seat.Deeds {
	if b.DB == nil {
		return nil
	}

	src := officeDeeds{db: b.DB}

	if b.Agent != nil {
		src.reg = b.Agent.Registry
	}

	return src
}

// The line of a tool that is not built in: no name of its own, no words
// of its own. In English, as the log is written, and in Bulgarian for the
// page that shows it.
var (
	officeLineIntegration = [2]string{"A tool of an integration.", "Инструмент на интеграция."}
	officeLineSkill       = [2]string{"A skill.", "Умение."}
)

// officeOwnLines are the things the program writes on its record under a
// name that is no tool a model may call, each with its fixed sentence.
var officeOwnLines = map[string][2]string{
	"code_agent":           {"A decision about the code agent's changes.", "Решение за промените на агента за код."},
	"move_to_spam":         {"Moves a message to spam, from the Mail page.", "Премества съобщение в спам, от страницата „Поща“."},
	ActionsTool:            {"The actions other programs may run were changed.", "Променени са действията, които другите програми могат да изпълняват."},
	ConnectTool:            {"Another program was connected to the assistant.", "Друга програма е свързана с асистента."},
	SwitchTool:             {"What other programs may ask was changed.", "Променено е какво могат да питат другите програми."},
	tasks.GoalInstallsTool: {"A question whether a goal may install what it needs.", "Въпрос дали една цел може да инсталира каквото ѝ трябва."},
}

/*
 * OfficeLogLine is what an office's log says of a deed, from the name on
 * the record: the name to write, and the one short line.
 *
 * Only a name the program itself gave is written, with the program's own
 * sentence about it (tools.Plain, in English). A skill and a tool of an
 * integration are named by somebody else, and a name somebody chose can
 * say something about them, so each goes under the fixed word the counts
 * use (agent.CountedAs). A name the program does not know (a skill or an
 * integration that has gone since) is written as an integration's.
 */
func OfficeLogLine(reg *tools.Registry, name string) (what, line string) {
	if reg != nil {
		if t, ok := reg.Get(name); ok {
			switch fixed, counted := agent.CountedAs(t); {
			case counted && fixed == store.CountedSkill:
				return fixed, officeLineSkill[0]
			case counted:
				return fixed, officeLineIntegration[0]
			}

			return name, tools.Plain(name, "en")
		}
	}

	if en, _ := officeOwnWords(name); en != "" {
		return name, en
	}

	return store.CountedIntegration, officeLineIntegration[0]
}

// officeOwnWords is the program's sentence about a name of its own, in
// English and Bulgarian; empty for a name that is not its own.
func officeOwnWords(name string) (en, bg string) {
	if en := tools.Plain(name, "en"); en != "" {
		return en, tools.Plain(name, "bg")
	}

	if pair, own := officeOwnLines[name]; own {
		return pair[0], pair[1]
	}

	return otherprograms.Asked(name)
}

/*
 * OfficeLogLineBG is a log line's sentence in Bulgarian, for the page:
 * only when the line carries exactly the program's English sentence for
 * what it names. Any other text (a line an earlier version wrote) has no
 * Bulgarian, and the page shows it as it is.
 */
func OfficeLogLineBG(what, line string) string {
	var en, bg string

	switch what {
	case store.CountedSkill:
		en, bg = officeLineSkill[0], officeLineSkill[1]
	case store.CountedIntegration:
		en, bg = officeLineIntegration[0], officeLineIntegration[1]
	default:
		en, bg = officeOwnWords(what)
	}

	if en == "" || en != line {
		return ""
	}

	return bg
}

// officeOutcome keeps how a deed ended to the words the record uses.
func officeOutcome(outcome string) string {
	switch outcome {
	case agent.DeedDone, agent.DeedFailed, agent.DeedWaiting, agent.DeedRefused:
		return outcome
	}

	return "other"
}

// StartOffice starts an office in a folder, with this computer as its
// administrator.
func (b *Brain) StartOffice(folder, name, keyText, myName string) (seat.Status, error) {
	st, err := b.Office.Start(folder, name, keyText, myName)
	if err != nil {
		return st, err
	}

	// What the assistant did before there was an office is not its log's.
	b.Office.SkipDeeds(b.officeDeeds())
	b.officeChanged()

	return b.Office.Status(), nil
}

// LookAtOffice is what the office in a folder says of itself, before
// anything is joined. Nothing is kept.
func (b *Brain) LookAtOffice(folder string) (seat.Seen, error) { return b.Office.Look(folder) }

// JoinOffice asks to join the office that was shown: the one with this
// fingerprint. Its key is pinned from now on.
func (b *Brain) JoinOffice(folder, myName, fingerprint string) (seat.Status, error) {
	st, err := b.Office.Join(folder, myName, fingerprint)
	if err != nil {
		return st, err
	}

	b.Office.SkipDeeds(b.officeDeeds())
	b.officeChanged()

	return st, nil
}

// LeaveOffice takes this computer out of its office: what the office
// shared leaves the brain, and its rules stop at once.
func (b *Brain) LeaveOffice(closing bool) error {
	held := b.Office.HeldAll()

	// The deeds not yet in the log are said before "left", now or when
	// the folder answers.
	if err := b.Office.LeaveWith(closing, b.officeDeeds()); err != nil {
		return err
	}

	// What waited for the office is its person's own to decide again.
	for _, h := range held {
		progress.DetailOnIn(progress.StepOf(h.Invocation), "No longer waits for the office", "Вече не чака офиса")
	}

	b.applyOffice()
	b.mirrorOffice()

	return nil
}

// OfficeStatus is the office as the page shows it.
func (b *Brain) OfficeStatus() seat.Status { return b.Office.Status() }

// officeStep ends a change only the computer that started the office
// makes: what it changed applies here at once.
func (b *Brain) officeStep(st seat.Status, err error) (seat.Status, error) {
	if err == nil {
		b.officeChanged()
	}

	return st, err
}

func (b *Brain) OfficeJoiners() ([]seat.Joiner, []office.RefusedFile, error) {
	return b.Office.Joiners()
}

// AcceptIntoOffice takes the seat that asked to join into the office: the
// one whose key is the one the page showed (key), and no other request
// that was put in its place since.
func (b *Brain) AcceptIntoOffice(id, key string, role office.Role, publishes bool) (seat.Status, error) {
	return b.officeStep(b.Office.Accept(id, key, role, publishes))
}

func (b *Brain) DeclineFromOffice(id string) error { return b.Office.Decline(id) }

func (b *Brain) RemoveFromOffice(id string) (seat.Status, error) {
	return b.officeStep(b.Office.RemoveSeat(id))
}

func (b *Brain) SetOfficeRole(id string, role office.Role) (seat.Status, error) {
	return b.officeStep(b.Office.SetRole(id, role))
}

func (b *Brain) SetOfficePublishes(id string, publishes bool) (seat.Status, error) {
	return b.officeStep(b.Office.SetPublishes(id, publishes))
}

func (b *Brain) RenameOffice(name string) (seat.Status, error) {
	return b.officeStep(b.Office.Rename(name))
}

func (b *Brain) SetOfficeLicence(keyText string) (seat.Status, error) {
	return b.officeStep(b.Office.SetLicence(keyText))
}

// ReadOfficeLicence is what a licence key says, before it is used.
func (b *Brain) ReadOfficeLicence(keyText string) (seat.LicenceView, error) {
	return b.Office.ReadLicence(keyText)
}

func (b *Brain) SetOfficeRules(r office.Rules) (seat.Status, error) {
	return b.officeStep(b.Office.SetRules(r))
}

func (b *Brain) SetOfficeApprovals(rules []office.Approval) (seat.Status, error) {
	return b.officeStep(b.Office.SetApprovals(rules))
}

/*
 * The shared library.
 */

// OfficeMirror is where the office's shared library is kept in a brain.
func OfficeMirror(root string) string { return filepath.Join(root, places.OfficeFolder) }

/*
 * mirrorOffice makes the brain's copy of the shared library what the
 * office believes now: new and changed files in, what was removed (or
 * whose publisher may not publish any more) out. What came or went is
 * learned or forgotten by the ordinary reading of documents, and the
 * skills are loaded again. With no office applying, the copy is removed.
 * Reports whether something came over.
 *
 * One at a time. A second one while files are coming over does not wait for
 * them; the first looks once more when it is done, because the office may
 * have been left meanwhile, and nobody looks again after that.
 */
func (b *Brain) mirrorOffice() bool {
	if b.Root == "" {
		return false
	}

	came := false

	b.office.mirrorAgain.Store(true)

	for b.office.mirrorAgain.Load() && b.office.mirror.TryLock() {
		for b.office.mirrorAgain.Swap(false) {
			came = b.mirrorOfficeOnce() || came
		}

		b.office.mirror.Unlock()
	}

	return came
}

// mirrorOfficeOnce is one look of it; mirrorOffice holds the lock.
func (b *Brain) mirrorOfficeOnce() bool {
	into := OfficeMirror(b.Root)

	applied := b.officeApplied()

	if applied == nil {
		// Only while not waiting to be let in again: a seat whose office
		// is over keeps nothing of it.
		if _, err := os.Lstat(into); err != nil {
			return false
		}

		account.Guard(into)

		if err := os.RemoveAll(into); err != nil {
			b.Log.Warn("what the office shared could not be removed", "error", err)

			return false
		}

		b.forgetOfficeGone()
		b.officeLibraryChanged()

		return false
	}

	if !b.libraryIsOf(applied.OfficeID, into) {
		return false
	}

	// What came over before the folder went away, or beside a file that
	// was not what its entry says, is here all the same: it is read.
	done, _ := b.Office.Mirror(into)

	if done.Changed() {
		b.Log.Info("the office's shared library was brought over", "added", len(done.Added), "removed", len(done.Removed))

		if len(done.Removed) > 0 {
			b.forgetOfficeGone()
		}

		b.officeLibraryChanged()
	}

	return len(done.Added) > 0
}

/*
 * libraryIsOf writes down whose documents the brain's copy of the library
 * holds, before the first of them comes over. What another office left there
 * (it was left while files were coming over) goes first, and what is known
 * from its documents is put away with it (store.SwitchLibraryOffice). False
 * when that could not be done: nothing comes over then, and the next round
 * tries again.
 */
func (b *Brain) libraryIsOf(id, into string) bool {
	if b.DB == nil || id == "" {
		return true
	}

	was, err := b.DB.LibraryOffice()

	if err == nil && was != "" && was != id {
		// Not in the middle of a bite of learning: what it read of the
		// office before would be written down as this one's.
		if !b.readingMu.TryLock() {
			return false
		}
		defer b.readingMu.Unlock()

		account.Guard(into)

		if err = os.RemoveAll(into); err == nil {
			b.forgetOfficeGone()
		}
	}

	if err == nil && was != id {
		err = b.DB.SwitchLibraryOffice(id, learning.Portable(into)+"/")
	}

	if err != nil {
		b.Log.Warn("the office's shared library could not be made ready", "error", err)
	}

	return err == nil
}

func (b *Brain) officeLibraryChanged() {
	if b.Agent != nil && b.Agent.Registry != nil {
		if _, err := b.ReloadSkills(); err != nil {
			b.Log.Warn("the skills could not be read again after the office's changed", "error", err)
		}
	}

	b.wakeReading()
}

/*
 * tidyOfficeLeftovers removes a copy of a shared library left in a brain
 * that is in no office (the program stopped between leaving and removing
 * it), and what is still believed from it, also when the copy is gone
 * already: nothing an office shared is read or believed after the office is
 * left. Once, when the program starts.
 */
func (b *Brain) tidyOfficeLeftovers() {
	if b.Root == "" || b.Office == nil || b.Office.Has() {
		return
	}

	into := OfficeMirror(b.Root)

	if _, err := os.Lstat(into); err == nil {
		account.Guard(into)

		if err := os.RemoveAll(into); err != nil {
			b.Log.Warn("what an office shared could not be removed", "error", err)
		}

		b.forgetOfficeGone()
	} else {
		b.forgetOfficeStrays()
	}

	// Left before the brain wrote down whose library it had: what it knows
	// from there is not the next office's.
	if b.DB == nil {
		return
	}

	was, err := b.DB.LibraryOffice()
	if err != nil || was != "" {
		return
	}

	under := learning.Portable(into) + "/"

	if known, err := b.DB.KnownSources(under); err != nil || len(known) == 0 {
		return
	}

	if err := b.DB.SwitchLibraryOffice(unknownOffice, under); err != nil {
		b.Log.Warn("what an office shared could not be put away", "error", err)
	}
}

// unknownOffice stands for an office left before that was written down.
const unknownOffice = "unknown"

/*
 * forgetOfficeStrays takes back what became believed, or came to wait on a
 * card, of a document of the office that is not here: a yes, a reading or a
 * document that was opening ended after the office was left. Whatever makes
 * a fact believed asks this after it, never only before: the office may go
 * at any moment. And every round of reading asks it, also while paused.
 */
func (b *Brain) forgetOfficeStrays() {
	if b.DB == nil || !b.rootIsHere() {
		return
	}

	b.forgetGoneUnder([]string{places.Office(b.Root)})
	b.dropOfficeCards()

	if err := b.DB.RetirePutAway(); err != nil {
		b.Log.Warn("what is known from another office could not be put away", "error", err)
	}

	// One that was being read into the index when the office was left. While
	// there is an office the index sees to that itself.
	if _, err := os.Lstat(places.Office(b.Root)); errors.Is(err, os.ErrNotExist) {
		if was, err := b.DB.LibraryOffice(); err == nil && was != "" && was != unknownOffice {
			b.forgetOfficeIndex()
		}
	}
}

/*
 * forgetOfficeGone takes out of the index and out of memory what came from
 * documents of the office that are here no more. It is part of removing
 * them and not of reading: a pause, the quiet hours or a round under way
 * hold up nothing of it.
 */
func (b *Brain) forgetOfficeGone() {
	if b.DB == nil {
		return
	}

	if !b.rootIsHere() {
		return
	}

	b.forgetOfficeIndex()

	// A document that comes back is read again, whatever its date: it may
	// say something else, and what waited on a card is asked again.
	b.readAgainWhenBack()

	b.forgetOfficeStrays()
}

// forgetOfficeIndex takes the documents of the office that are here no more
// out of the index.
func (b *Brain) forgetOfficeIndex() {
	folder := places.Office(b.Root)

	docs, err := b.DB.IndexedDocuments(docindex.Model)
	if err != nil {
		b.Log.Warn("what the office shared could not be taken out of the index", "error", err)
	}

	var gone []int64

	for _, d := range docs {
		if !under(filepath.Clean(d.Path), []string{folder}) {
			continue
		}

		if _, err := os.Lstat(d.Path); errors.Is(err, os.ErrNotExist) {
			gone = append(gone, d.ID)
		}
	}

	if err := b.DB.ForgetIndexedDocument(gone...); err != nil {
		b.Log.Warn("documents of the office could not be taken out of the index", "error", err)
	}
}

func (b *Brain) readAgainWhenBack() {
	known, err := b.DB.KnownSources(learning.Portable(places.Office(b.Root)) + "/")
	if err != nil {
		b.Log.Warn("what was read of the office's documents could not be listed", "error", err)

		return
	}

	var gone []string

	for source := range known {
		path, ok := pathOf(source)
		if !ok {
			continue
		}

		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			gone = append(gone, source)
		}
	}

	if err := b.DB.ReadAgain(gone...); err != nil {
		b.Log.Warn("documents of the office could not be put on the list to read again", "error", err)
	}
}

// rootIsHere is whether the brain's own folder is really here. While it is
// away (a drive pulled out, also with an empty folder left in its place)
// nothing in it is gone.
func (b *Brain) rootIsHere() bool {
	_, err := os.Stat(b.DBPath)

	return err == nil
}

// dropOfficeCards takes away what waits for its person from documents of the
// office that are here no more: a yes given now would be about words nobody
// here has.
func (b *Brain) dropOfficeCards() {
	if b.DB == nil || !b.rootIsHere() {
		return
	}

	sources, err := b.DB.WaitingSources()
	if err != nil {
		b.Log.Warn("what waits from the office's documents could not be read", "error", err)

		return
	}

	var gone []string

	for _, source := range sources {
		path, ok := pathOf(source)
		if !ok || !under(path, []string{places.Office(b.Root)}) {
			continue
		}

		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			gone = append(gone, source)
		}
	}

	err = b.DB.DropWaiting(gone...)
	if err == nil {
		// Asked again when the document is back.
		err = b.DB.ReadAgain(slices.DeleteFunc(gone, func(s string) bool { return strings.HasPrefix(s, store.CorrectedFrom) })...)
	}

	if err != nil {
		b.Log.Warn("what waits from the office's documents could not be taken away", "error", err)
	}
}

// giveBackEach bounds opening one document that is back, and giveBackFor all
// of them in one round: the learning waits behind it. A test sets them.
var (
	giveBackEach = learning.ReadingTimeout
	giveBackFor  = learning.ReadingTimeout + learning.ReadingTimeout/2
)

// openTries counts, per document as it is on the disk, how often it was slow
// to open and gave nothing. After docindex.MostTimeouts times it is left
// alone until it changes, "Read again", or the next start.
type openTries struct {
	mu    sync.Mutex
	times map[string]int

	// last is the document tried last.
	last string
}

// inTurn is the documents in the order of a round: those behind the one
// tried last, then the rest.
func (o *openTries) inTurn(sorted []string) []string {
	o.mu.Lock()
	defer o.mu.Unlock()

	at, found := slices.BinarySearch(sorted, o.last)
	if found {
		at++
	}

	return slices.Concat(sorted[at:], sorted[:at])
}

func (o *openTries) at(path string) {
	o.mu.Lock()
	o.last = path
	o.mu.Unlock()
}

func (o *openTries) over(key string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()

	return o.times[key] >= docindex.MostTimeouts
}

func (o *openTries) add(key string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.times == nil {
		o.times = map[string]int{}
	}

	o.times[key]++
}

func (o *openTries) forget() {
	o.mu.Lock()
	o.times = nil
	o.mu.Unlock()
}

/*
 * openReturned is what a document that is back says now, or nothing when it
 * did not open (this time, or too often before) or is not the same one any
 * more once it has been read.
 */
func (b *Brain) openReturned(ctx context.Context, path string) learning.Observations {
	info, err := os.Lstat(path)
	if err != nil || b.hiddenPassage(path) {
		return nil
	}

	key := fmt.Sprintf("%s\x00%d\x00%d", path, info.Size(), info.ModTime().UnixNano())
	if b.office.opened.over(key) {
		return nil
	}

	each, cancel := context.WithTimeout(ctx, giveBackEach)
	defer cancel()

	began := time.Now()

	said := learning.ReadContents(each, learning.ContentsWanted([]learning.Document{{Path: path}}), b.Settings().Owner)

	// One that says at once that it does not open costs nothing to ask
	// again; one cut short by the end of the step was not given its time.
	if len(said) == 0 && ctx.Err() == nil && time.Since(began) >= giveBackEach/10 {
		b.office.opened.add(key)
	}

	// Opening may take half a minute: the office may have been left in it.
	now, err := os.Lstat(path)
	if err != nil || now.Size() != info.Size() || !now.ModTime().Equal(info.ModTime()) {
		return nil
	}

	return said
}

/*
 * giveBackOffice believes again what went with a document of the office that
 * is back: a licence that was renewed, a document published again. Only what
 * the document still says, word for word as it is read now, and a correction
 * its person made of such a line; what it says no more stays retired. Asked
 * of nobody twice, and no model is needed for it.
 *
 * Each document is opened once a round, whatever became of it, and the whole
 * has a limit of its own. What is left is for the next round, which begins
 * behind the last one opened: documents that do not open never keep the
 * others waiting.
 */
func (b *Brain) giveBackOffice(ctx context.Context) {
	if b.DB == nil {
		return
	}

	taken, err := b.DB.TakenBack()
	if err != nil {
		b.Log.Warn("what went with the office's documents could not be read", "error", err)

		return
	}

	facts := map[string][]store.ReadingFact{}

	for _, f := range taken {
		path, _ := pathOf(f.Source)
		facts[path] = append(facts[path], f)
	}

	ctx, cancel := context.WithTimeout(ctx, giveBackFor)
	defer cancel()

	back := 0

	for _, path := range b.office.opened.inTurn(slices.Sorted(maps.Keys(facts))) {
		if ctx.Err() != nil || b.readingHeld() {
			break
		}

		// The line about the file needs no opening of it.
		listed, read := listings(facts[path])
		if len(listed) > 0 {
			back += b.giveBackListed(path, listed)
		}

		if len(read) == 0 {
			continue
		}

		said := b.openReturned(ctx, path)

		// One cut short by the end of the step is the first of the next.
		if len(said) > 0 || ctx.Err() == nil {
			b.office.opened.at(path)
		}

		if len(said) > 0 {
			back += b.giveBack(ctx, path, said, read)
		}
	}

	if back > 0 {
		b.forgetOfficeStrays()
		b.Log.Info("the office's documents are back, and what was agreed from them", "memories", back)
	}
}

// listings parts the facts about a file itself ("document:") from those it
// says.
func listings(facts []store.ReadingFact) (listed, read []store.ReadingFact) {
	for _, f := range facts {
		if strings.HasPrefix(strings.TrimPrefix(f.Source, store.CorrectedFrom), "document:") {
			listed = append(listed, f)
		} else {
			read = append(read, f)
		}
	}

	return listed, read
}

/*
 * giveBackListed is giveBack for the line about the file: it is back when the
 * file is. That line is the program's own and is written again by itself, so
 * only what its person corrected of it is given back.
 */
func (b *Brain) giveBackListed(path string, facts []store.ReadingFact) int {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || b.hiddenPassage(path) {
		return 0
	}

	back := 0

	for _, f := range facts {
		theirs := strings.HasPrefix(f.Source, store.CorrectedFrom)

		if err := b.DB.GiveBack(f.ID, theirs); err != nil {
			b.Log.Warn("a memory of a document that is back could not be brought back", "fact", f.ID, "error", err)
		} else if theirs {
			back++
		}
	}

	// It went while they were given back: they go again, at once.
	if _, err := os.Lstat(path); err != nil {
		b.forgetOfficeStrays()
	}

	return back
}

// giveBack believes again those of the facts that the document at path says,
// and reports how many.
func (b *Brain) giveBack(ctx context.Context, path string, said learning.Observations, facts []store.ReadingFact) int {
	back := 0

	for _, f := range facts {
		says := f.Said != "" && said.StillSays(ctx, f.Said)
		still := says || f.Kept()

		// Turned down for another document while this one was away: it is on
		// the list to be read again, and asks then.
		if says && !f.Kept() && f.Said == f.Content && b.Learner != nil {
			if down, err := b.Learner.TurnedDown(f.Said); err != nil || down {
				if err = errors.Join(err, b.DB.GiveBack(f.ID, false), b.DB.ReadAgain(f.Source)); err != nil {
					b.Log.Warn("a memory of a document that is back could not be asked about", "fact", f.ID, "error", err)
				}

				continue
			}
		}

		// Out of time while the rest of it was looked through: next round.
		if ctx.Err() != nil {
			break
		}

		// Theirs to let go, as when it changes under their eyes.
		if !still {
			if _, err := b.DB.AskToKeep(f); err != nil {
				b.Log.Warn("a memory a document that is back no longer says could not be asked about", "fact", f.ID, "error", err)
			}

			continue
		}

		// Learned again meanwhile: once is enough.
		if still {
			believed, err := b.DB.FactsFromSource("reading:" + learning.Portable(path))
			if err != nil {
				continue
			}

			if slices.ContainsFunc(believed, func(g store.Fact) bool { return store.SameWording(g.Content, f.Content) }) {
				still = false
			}
		}

		if err := b.DB.GiveBack(f.ID, still); err != nil {
			b.Log.Warn("a memory of a document that is back could not be brought back", "fact", f.ID, "error", err)

			continue
		}

		if still {
			back++
		}
	}

	// It went while they were given back: they go again, at once.
	if _, err := os.Lstat(path); err != nil {
		b.forgetOfficeStrays()
	}

	return back
}

/*
 * OfficeLibrary is the shared library as the office believes it now, and
 * what of it is not used here and why: the entry files that were not
 * believed, and the skills that are not loaded because they have the
 * name of one of the program's own.
 */
func (b *Brain) OfficeLibrary() ([]seat.Item, []library.Refused, error) {
	items, refused, err := b.Office.Library()

	if b.Root != "" {
		for _, file := range skills.OfficeRefused(b.Root, b.isOwnToolName) {
			r := library.Refused{Name: file, Why: seat.ReservedName}

			for _, it := range items {
				if it.Kind == library.Skill && it.Name == file {
					r.By = it.By
				}
			}

			refused = append(refused, r)
		}
	}

	return items, refused, err
}

// isOwnToolName is whether a name is a tool's that is no skill: what a
// shared skill may not be called.
func (b *Brain) isOwnToolName(name string) bool {
	if b.Agent == nil || b.Agent.Registry == nil {
		return false
	}

	t, ok := b.Agent.Registry.Get(name)
	if !ok {
		return false
	}

	// A skill is offered as a tool too, and is no tool of the program's.
	if s, is := t.(interface{ ASkill() bool }); is && s.ASkill() {
		return false
	}

	return true
}

/*
 * PublishToOffice adds one file the person chose to the shared library:
 * a document, or a skill's text file. One ordinary file by its full path,
 * never a folder and never through a link, and never one in a place this
 * program protects (keys, passwords, the brain itself): what is published
 * is copied to every seat of the office.
 */
func (b *Brain) PublishToOffice(kind library.Kind, path string) (library.Entry, error) {
	path = strings.TrimSpace(path)

	if path == "" || !filepath.IsAbs(path) {
		return library.Entry{}, seat.Refused(seat.NotAFile, "a file is published by its full path")
	}

	path = filepath.Clean(path)

	// Said before the file is opened at all.
	if !b.Office.Has() {
		return library.Entry{}, seat.Refused(seat.NoOffice, "this computer is in no office")
	}

	if !b.Office.MayPublish() {
		return library.Entry{}, seat.Refused(seat.MayNotPublish, "this seat may not add to the shared library")
	}

	if b.inTheBrainItself(path) {
		return library.Entry{}, seat.Refused(seat.Protected, "%s is the brain's own: it is not published", filepath.Base(path))
	}

	// A link is refused as a link, before anything is said about where it
	// leads: since 2.0.2 the protection below follows links, and a refusal
	// that named the rule a link's target falls under would tell whoever
	// asked what is at the other end.
	if linked, err := os.Lstat(path); err == nil && linked.Mode()&os.ModeSymlink != 0 {
		return library.Entry{}, seat.Refused(seat.NotAFile, "that is not one ordinary file")
	}

	// Which rule is not said: a folder on the way may be a link, and the
	// rule's name would say what is at the other end (review of 2.0.2).
	if _, held := protect.Ask(path); held {
		return library.Entry{}, seat.Refused(seat.Protected, "%s is in a place this program protects: it is not published", filepath.Base(path))
	}

	if protect.IsSensitive(path) {
		return library.Entry{}, seat.Refused(seat.Protected, "%s is in a place this program protects: it is not published", filepath.Base(path))
	}

	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return library.Entry{}, seat.Refused(seat.NotAFile, "that is not one ordinary file")
	}

	// And where it really is, when a folder on the way is a link.
	if real, err := filepath.EvalSymlinks(path); err == nil && real != path {
		if _, held := protect.Ask(real); held || protect.IsSensitive(real) || b.inTheBrainItself(real) {
			return library.Entry{}, seat.Refused(seat.Protected, "%s is in a place this program protects: it is not published", filepath.Base(path))
		}
	}

	if info.Size() > library.MaxFor(kind) {
		return library.Entry{}, &library.Refusal{Key: library.TooBig, What: "that file is larger than the shared library takes"}
	}

	beforeAPublishedFileIsOpened()

	file, err := os.Open(path)
	if err != nil {
		return library.Entry{}, seat.Refused(seat.NotAFile, "that file could not be opened")
	}
	defer file.Close()

	// The file that was opened is the one that was looked at.
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return library.Entry{}, seat.Refused(seat.NotAFile, "that file changed while it was being read")
	}

	data, err := io.ReadAll(io.LimitReader(file, library.MaxFor(kind)+1))
	if err != nil {
		return library.Entry{}, seat.Refused(seat.NotAFile, "that file could not be read")
	}

	return b.publishToOffice(kind, filepath.Base(path), data)
}

// beforeAPublishedFileIsOpened stands between the look at a file and its
// opening, for the test that swaps the file there.
var beforeAPublishedFileIsOpened = func() {}

/*
 * inTheBrainItself is whether a path is in this brain's own folder: its
 * memory, its settings, its keys, the office's state. Asked here as well
 * as of package protect, whose rule for the brain is switched on by the
 * program when it starts. The knowledge folder is the one part of a
 * brain that is its person's documents.
 */
func (b *Brain) inTheBrainItself(path string) bool {
	if b.Root == "" {
		return false
	}

	for _, root := range []string{b.Root, realOrSame(b.Root)} {
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}

		if first, _, _ := strings.Cut(rel, string(filepath.Separator)); first == places.KnowledgeFolder && rel != places.KnowledgeFolder {
			continue
		}

		return true
	}

	return false
}

func realOrSame(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}

	return path
}

// PublishSkillToOffice adds a skill, given as its text, to the library.
func (b *Brain) PublishSkillToOffice(name, text string) (library.Entry, error) {
	name = strings.TrimSpace(name)
	if name != "" && !strings.HasSuffix(strings.ToLower(name), ".md") {
		name += ".md"
	}

	return b.publishToOffice(library.Skill, name, []byte(text))
}

func (b *Brain) publishToOffice(kind library.Kind, name string, data []byte) (library.Entry, error) {
	// A skill is not published under a name of the program's own: no
	// seat would load it (skills, reserved.go), and it must not look as
	// if the office had replaced a built-in procedure.
	if kind == library.Skill && skills.Reserved(skills.OfficeName(string(data), name), b.isOwnToolName) {
		return library.Entry{}, seat.Refused(seat.ReservedName,
			"a shared skill cannot have the name of a built-in procedure or of a tool: give it a name of its own")
	}

	entry, err := b.Office.Publish(kind, name, data)
	if err != nil {
		return entry, err
	}

	b.wakeOffice()

	return entry, nil
}

// RemoveFromOfficeLibrary takes an item out of the shared library.
func (b *Brain) RemoveFromOfficeLibrary(id string) error {
	if err := b.Office.RemoveEntry(id); err != nil {
		return err
	}

	b.wakeOffice()

	return nil
}

/*
 * Approvals in the office.
 */

// officeWaits are the approval rules of the office a call waits under:
// those naming an action of the call and not this seat. Empty with no
// office, and for a call that only reads.
func (b *Brain) officeWaits(tool tools.Tool, args json.RawMessage) []seat.Wait {
	if b.Office == nil || !b.Office.Has() || tool == nil {
		return nil
	}

	actions := tools.ActionsOf(tool, args)
	if len(actions) == 0 {
		return nil
	}

	return b.Office.Needs(actions)
}

// officeWaitsWho is officeWaits as the loop's card says it.
func (b *Brain) officeWaitsWho(tool tools.Tool, args json.RawMessage) (string, string) {
	waits := b.officeWaits(tool, args)
	if len(waits) == 0 {
		return "", ""
	}

	return seat.WaitsFor(waits), officeWaitsBG(waits)
}

// officeActionsBG names the office's six kinds of action in Bulgarian.
var officeActionsBG = map[string]string{
	"send": "изпращане", "post": "публикуване", "commit": "запис на код",
	"files": "промяна на файлове", "purchase": "покупка", "delete": "изтриване",
}

// officeWaitsBG is seat.WaitsFor on a Bulgarian card: the same names,
// joined in Bulgarian.
func officeWaitsBG(waits []seat.Wait) string {
	var parts []string

	for _, w := range waits {
		who := strings.Join(w.Who, " или ")
		if who == "" {
			who = "някого, когото офисът още не е посочил"
		}

		if len(waits) > 1 {
			action := officeActionsBG[w.Action]
			if action == "" {
				action = w.Action
			}

			who += " (" + action + ")"
		}

		parts = append(parts, who)
	}

	return strings.Join(parts, "; ")
}

/*
 * officeRefuses is why a step that cannot wait for anybody is not run:
 * something the program does by itself in the middle of other work (a
 * project's engine step, an action another program asked for), when the
 * office wants such a call approved by somebody else. Empty otherwise.
 */
func (b *Brain) officeRefuses(tool tools.Tool, args json.RawMessage) string {
	waits := b.officeWaits(tool, args)
	if len(waits) == 0 {
		return ""
	}

	return "this needs an approval in your office from " + seat.WaitsFor(waits) +
		", and a step run this way cannot wait for one: ask for it in a conversation, where it is shown and sent for approval"
}

type officeYesKey struct{}

// withOfficeYes marks a decision carried in ctx as the office's: every
// action of the call was approved there by somebody its rules name.
func withOfficeYes(ctx context.Context, how *store.OfficeWait) context.Context {
	return context.WithValue(ctx, officeYesKey{}, how)
}

func officeYesOf(ctx context.Context) *store.OfficeWait {
	how, _ := ctx.Value(officeYesKey{}).(*store.OfficeWait)

	return how
}

// officeWaitOf is what a card says about its approval in the office.
func officeWaitOf(h seat.Held) *store.OfficeWait {
	out := &store.OfficeWait{
		WaitsFor: seat.WaitsFor(h.Waits), Request: h.Request.ID, Asked: h.Request.Asked, Written: h.Written,
		State: string(approve.Waiting),
	}

	for _, w := range h.Waits {
		out.Waits = append(out.Waits, store.OfficeAction{Action: w.Action, Who: append([]string{}, w.Who...), Note: w.Note})
	}

	return out
}

/*
 * WithOffice says on each waiting card what its office asks: for a call
 * that waits there already, who it waits for; for one the person has not
 * answered yet, who else will be asked after their yes ("needed").
 */
func (b *Brain) WithOffice(list []store.Invocation) []store.Invocation {
	if b.Office == nil || !b.Office.Has() || b.Agent == nil {
		return list
	}

	for i := range list {
		if list[i].Status != store.InvocationPending {
			continue
		}

		if h, held := b.Office.HeldFor(list[i].ID); held {
			list[i].Office = officeWaitOf(h)

			continue
		}

		tool, ok := b.Agent.Registry.Get(list[i].Tool)
		if !ok {
			continue
		}

		if waits := b.officeWaits(tool, json.RawMessage(list[i].Arguments)); len(waits) > 0 {
			wait := officeWaitOf(seat.Held{Waits: waits})
			wait.State, wait.Asked = "needed", time.Time{}
			list[i].Office = wait
		}
	}

	return list
}

/*
 * holdForOffice is the yes of this computer (its person's on the card, a
 * standing permission, the quiet hours) to a call the office wants
 * approved by somebody else: the call does not run. A request is made and
 * kept, and written into the office folder at once or when the folder is
 * back; the card stays, saying who it waits for. Reports false when the
 * office asks nothing of this call (any more), and the yes is enough.
 */
func (b *Brain) holdForOffice(inv store.Invocation, itself bool) (store.Invocation, bool, error) {
	if b.Office == nil || !b.Office.Has() || b.Agent == nil || inv.Status != store.InvocationPending {
		return inv, false, nil
	}

	if IsPermitQuestion(inv) || IsMessage(inv) || IsGoalInstalls(inv) {
		return inv, false, nil
	}

	tool, ok := b.Agent.Registry.Get(inv.Tool)
	if !ok {
		return inv, false, nil
	}

	waits := b.officeWaits(tool, json.RawMessage(inv.Arguments))

	if len(waits) == 0 {
		// The rule went, or names this seat now: nothing to wait for.
		if _, held := b.Office.HeldFor(inv.ID); held {
			b.Office.Done(inv.ID, "")
		}

		return inv, false, nil
	}

	if h, held := b.Office.HeldFor(inv.ID); held {
		inv.Office = officeWaitOf(h)

		return inv, true, nil
	}

	h, err := b.Office.HoldCall(inv.ID, waits, inv.Tool, b.officeAskLine(tool, json.RawMessage(inv.Arguments)),
		officeCallHash(inv.Tool, inv.Arguments))
	if err != nil {
		// Not asked, so not run: the card stays the person's to answer.
		switch seat.Why(err) {
		case seat.FileMissing, seat.FileDamaged, seat.FilePlain:
			return inv, true, errors.New(OfficeFileGoneResult)
		}

		return inv, true, errors.New("this needs an approval in your office and the request could not be kept: " + err.Error())
	}

	// A question that would have answered itself in the quiet hours has
	// been answered, by the hours or by its person: it waits for the
	// office now, and runs when the office says yes.
	if inv.AnswersItself || itself {
		_ = b.DB.NoLongerAnswersItself(inv.ID)
	}

	inv.Office = officeWaitOf(h)

	progress.DetailOnIn(progress.StepOf(inv.ID), "Waits for "+inv.Office.WaitsFor+" in your office",
		"Чака "+inv.Office.WaitsFor+" във вашия офис")

	b.Happens.Say(protocol.New(protocol.ProgressUpdate, "Waits for an approval in the office").
		With(map[string]any{"invocation": inv.ID, "tool": inv.Tool, "office": inv.Office}))

	b.Log.Info("a call waits for an approval in the office", "invocation", inv.ID, "tool", inv.Tool)

	// Written at once when the folder answers; kept for later when not.
	b.wakeOffice()

	return inv, true, nil
}

/*
 * officeAskLine is a call as the request for its approval says it: what
 * kind of thing it is in the program's own fixed words, then who and
 * what (the recipient, the subject, the names of what is attached), then
 * its text. In that order because a request is one line of a few hundred
 * characters and a longer one is cut at its end, with a mark that says
 * how much is not shown (approve.Shorten): what is cut is the text,
 * never where it goes.
 */
func (b *Brain) officeAskLine(tool tools.Tool, args json.RawMessage) string {
	var parts []string

	if _, sentence := OfficeLogLine(b.Agent.Registry, tool.Name()); sentence != "" {
		parts = append(parts, sentence)
	}

	head, text := tools.ForApprover(tool, args)

	for _, part := range []string{head, text} {
		if part = strings.Join(strings.Fields(part), " "); part != "" {
			parts = append(parts, part)
		}
	}

	return redact.Text(strings.Join(parts, " | "))
}

/*
 * OfficeAskLead is the fixed sentence a request's line begins with (the
 * program's own words about the tool, in English, as officeAskLine wrote
 * them) and the same sentence in Bulgarian, for a page that shows the
 * request: empty when the line begins with no sentence of the program's.
 * The line itself is what its seat signed and is not changed.
 */
func (b *Brain) OfficeAskLead(tool, summary string) (en, bg string) {
	lead, _, _ := strings.Cut(summary, " | ")

	var reg *tools.Registry
	if b.Agent != nil {
		reg = b.Agent.Registry
	}

	what, _ := OfficeLogLine(reg, tool)

	// By the tool as this computer knows it, else by the two fixed lines
	// of a tool that is somebody else's (the asker's skill or integration).
	for _, name := range []string{what, tool, store.CountedIntegration, store.CountedSkill} {
		if said := OfficeLogLineBG(name, lead); said != "" {
			// The line of a file is the program's own words too, around
			// the path: it is said in Bulgarian with them.
			if file, fileBG := officeFileLine(strings.TrimPrefix(summary, lead+" | ")); tool == "write_file" && file != "" {
				return summary, said + " | " + fileBG
			}

			return lead, said
		}
	}

	return "", ""
}

// officeFile is the line of write_file as its card says it in English
// (tools.WriteFile), and nothing before or after it.
var officeFile = regexp.MustCompile(`^(Create|OVERWRITE) (.+) \((\d+) bytes\)$`)

// officeFileLine is that line and the same in Bulgarian; empty for any
// other text, which is shown as it came.
func officeFileLine(text string) (en, bg string) {
	m := officeFile.FindStringSubmatch(text)
	if m == nil {
		return "", ""
	}

	does := "Създаване на"
	if m[1] == "OVERWRITE" {
		does = "ПРЕЗАПИСВАНЕ на"
	}

	return text, does + " " + m[2] + " (" + m[3] + " байта)"
}

/*
 * ShownFolder is a folder as a page names it: "~" for the person's home
 * folder at its beginning, so a line on a page (and a picture of it)
 * carries no account name.
 */
func ShownFolder(folder string) string {
	home, err := account.Home()
	if err != nil || home == "" {
		return folder
	}

	home = filepath.Clean(home)

	if folder == home {
		return "~"
	}

	if rest, in := strings.CutPrefix(folder, home+string(filepath.Separator)); in {
		return "~" + string(filepath.Separator) + rest
	}

	return folder
}

// OfficeFileGoneResult is what a person is told when a call needs the
// office's approval and this computer's own office file cannot be used.
const OfficeFileGoneResult = "Not sent for approval: the office's file on this computer cannot be used, so nothing can be sent to your office. " +
	"On the Business page, leave the office, or leave and join it again."

/*
 * officeCallHash names one call: the tool and its arguments as they are
 * kept (pinned: what a yes carries out). The request for approval
 * carries it, and the call is held to it again before it runs.
 */
func officeCallHash(tool, arguments string) string {
	sum := sha256.Sum256([]byte(tool + "\n" + arguments))

	return hex.EncodeToString(sum[:])
}

// officeHoldNow is the loop's: a call nothing here would have asked about
// waits for the office from the moment it is on the record.
func (b *Brain) officeHoldNow(_ context.Context, id int64) {
	inv, err := b.DB.Invocation(id)
	if err != nil || inv == nil {
		return
	}

	if _, _, err := b.holdForOffice(*inv, false); err != nil {
		b.Log.Warn("a call could not be sent to the office for approval", "invocation", id, "error", err)
	}
}

// officeNote is a note an approver wrote, as text to show: one line, of a
// length a card can carry. Never read as an instruction by anything.
func officeNote(note string) string {
	note = strings.Join(strings.Fields(note), " ")

	if utf8.RuneCountInString(note) > 300 {
		note = string([]rune(note)[:300]) + "…"
	}

	return note
}

/*
 * settleOffice carries out, or ends, every waiting call whose request was
 * decided: approved runs it once, through the same door a yes on the card
 * goes through; refused and expired end it with the reason; and a call
 * whose office no longer applies here is its person's again.
 *
 * Once: the row moves from waiting before anything is done, so a program
 * stopped in the middle finds the row decided when it starts again and
 * does nothing a second time. Stopped before the row moved, it finds the
 * approval still in the folder and carries it out then.
 */
func (b *Brain) settleOffice(ctx context.Context) (approved []func()) {
	if b.DB == nil {
		return nil
	}

	b.endStoppedInTheOffice(ctx)

	for _, s := range b.Office.Settle() {
		id := s.Held.Invocation

		// Being carried out by an earlier round: its end tidies it.
		if _, busy := b.office.carrying.Load(id); busy {
			continue
		}

		inv, err := b.DB.Invocation(id)
		if err != nil {
			continue
		}

		if inv == nil || inv.Status != store.InvocationPending {
			// Decided or gone some other way: only the request is tidied.
			b.Office.Done(id, "")

			continue
		}

		how := officeWaitOf(s.Held)
		how.State, how.By, how.Note = string(s.Outcome.State), s.ByName, officeNote(s.Outcome.Note)

		switch s.Outcome.State {
		case approve.Approved:
			/*
			 * The yes was for one call: the one the request names by
			 * its hash. Anything else under this card now (its
			 * arguments were changed since) was approved by nobody.
			 */
			if asked := s.Held.Request.Args; asked != "" && asked != officeCallHash(inv.Tool, inv.Arguments) {
				how.State = officeChanged
				b.endedByOffice(ctx, *inv, how)
				b.Office.Done(id, "not carried out")

				continue
			}

			/*
			 * And judged again by the office's rules as they are NOW:
			 * a rule added while it waited is waited for too. The
			 * request that was answered did not ask about it, so it is
			 * asked again, for everything the call needs today.
			 */
			if tool, ok := b.Agent.Registry.Get(inv.Tool); ok {
				if more := b.officeWaits(tool, json.RawMessage(inv.Arguments)); asksMore(more, s.Held.Request.Actions) {
					b.Office.Done(id, "")

					if _, _, err := b.holdForOffice(*inv, false); err != nil {
						b.Log.Warn("a call could not be sent to the office again after its rules changed", "invocation", id, "error", err)
					}

					continue
				}
			}

			b.office.carrying.Store(id, true)

			approved = append(approved, func() {
				defer b.office.carrying.Delete(id)

				_, err := b.decide(withOfficeYes(ctx, how), id, true, false)

				b.Office.Done(id, b.endInOffice(id, err))
			})

		case approve.Refused, approve.Expired:
			b.endedByOffice(ctx, *inv, how)
			b.Office.Done(id, string(s.Outcome.State))

		case seat.Released:
			progress.DetailOnIn(progress.StepOf(id), "No longer waits for the office", "Вече не чака офиса")
			b.Office.Done(id, "")
		}
	}

	return approved
}

// How a call approved in the office ended, as the office's log has it.
const (
	carriedOut   = "carried out"
	notConfirmed = "not confirmed"
	didNotWork   = "failed"
)

/*
 * endInOffice is how an approved call ended, by the record of what was done:
 * an error alone does not say it. A message the mail server never confirmed
 * may have been sent, a command that ended with an error code gives no error
 * (sixth review, 28.12.2026).
 */
func (b *Brain) endInOffice(id int64, err error) string {
	if d, known, dbErr := b.DB.DeedOfInvocation(id); dbErr == nil && known {
		switch {
		case mayBeDone(d):
			return notConfirmed
		case ranWithACode(d), d.Outcome == agent.DeedDone:
			return carriedOut
		}

		return didNotWork
	}

	if err != nil {
		return didNotWork
	}

	return carriedOut
}

// mayBeDone is whether nobody can say that a deed was not done: nothing
// confirmed it, or it did not go this time and an earlier try may have.
func mayBeDone(d store.Deed) bool {
	return d.Outcome == agent.DeedUnknown && !ranWithACode(d) || strings.HasSuffix(d.Result, notdone.EarlierUnsure)
}

// ranWithACode is a command that only asked something and answered with a
// code: it ran.
func ranWithACode(d store.Deed) bool {
	return d.Outcome == agent.DeedUnknown && strings.HasPrefix(d.Result, "Exited with code ")
}

// asksMore is whether the rules a call waits under now name an action
// the answered request did not ask about.
func asksMore(now []seat.Wait, asked []string) bool {
	for _, w := range now {
		if !slices.Contains(asked, w.Action) {
			return true
		}
	}

	return false
}

/*
 * endStoppedInTheOffice ends the calls a program before this one left in
 * the middle: approved in the office, the row moved to "approved", and
 * the program stopped before the deed was finished and written down. Such
 * a row is told by two things kept in two places, both written before the
 * deed: the request still held here, and the row no longer waiting. In a
 * running program the two are seen together only for a call this program
 * is carrying out at the moment, outside the round's lock, and those are
 * known by their number (carrying) and passed over.
 *
 * It ends as failed with one fixed outcome, on the record of what was
 * done and in the office's log, and is never carried out again: nobody
 * can say from here how far the deed got. No look at the folder is
 * needed, so it ends the same way while the folder is away.
 */
func (b *Brain) endStoppedInTheOffice(ctx context.Context) {
	for _, h := range b.Office.HeldAll() {
		// Being carried out right now, by this program: not stopped.
		if _, busy := b.office.carrying.Load(h.Invocation); busy {
			continue
		}

		inv, err := b.DB.Invocation(h.Invocation)
		if err != nil || inv == nil || inv.Status != store.InvocationApproved {
			continue
		}

		// A message may be with the mail server already.
		result, outcome, said := OfficeStoppedResult, agent.DeedFailed, "not carried out"
		if d, lasting := tools.DeedOf(inv.Tool, b.toolNamed(inv.Tool), json.RawMessage(inv.Arguments), "en"); lasting && d.Kind == notdone.Sent {
			result, outcome, said = OfficeStoppedSending, agent.DeedUnknown, notConfirmed
		}

		if err := b.DB.CompleteInvocation(inv.ID, store.InvocationFailed, result); err != nil {
			// Still approved: found again at the next round.
			continue
		}

		how := officeWaitOf(h)
		how.State = string(approve.Approved)

		inv.Status, inv.Result, inv.Office = store.InvocationFailed, result, how

		b.recordInvocation(*inv, outcome, "", true, "", "")
		b.Office.Done(inv.ID, said)

		progress.DetailOnIn(progress.StepOf(inv.ID), "Approved in your office, but the program stopped before it was carried out",
			"Одобрено във вашия офис, но програмата спря, преди да бъде изпълнено")

		b.Log.Info("a call approved in the office was left in the middle by a program that stopped: ended, not repeated",
			"invocation", inv.ID, "tool", inv.Tool)

		b.carryOn(ctx, *inv)
	}
}

// OfficeRefusedResult and OfficeExpiredResult begin what a card says when
// its call ended in the office.
const (
	OfficeRefusedResult = "Not done: refused in your office"
	OfficeExpiredResult = "Not done: nobody in your office approved it within seven days"
)

/*
 * OfficeStoppedResult is what a card says when its office approved the
 * call and the program stopped before the deed was finished. Whether any
 * of it was done cannot be known from here, so it is never started again
 * by itself: its person looks, and asks again.
 */
const OfficeStoppedResult = "Not done: approved in your office, but the program stopped before this was carried out. " +
	"It was not started again by itself: check, and ask again if it is still needed."

// OfficeStoppedSending is the same for a message: it may have gone.
const OfficeStoppedSending = "It may have been sent: approved in your office, but the program stopped while it was sending. " +
	"It was not started again by itself: look in your Sent folder before you ask again."

// toolNamed is the tool that runs by a name, or nil.
func (b *Brain) toolNamed(name string) tools.Tool {
	if b.Agent == nil || b.Agent.Registry == nil {
		return nil
	}

	tool, _ := b.Agent.Registry.Get(name)

	return tool
}

/*
 * OfficeChangedResult is what a card says when its office said yes to
 * one call and another one stood under the card when the yes came: the
 * arguments were changed after the request was written. Not carried out;
 * asked again, the new call is what the approver is shown.
 */
const OfficeChangedResult = "Not done: this is not the call your office approved. " +
	"It changed after the request was sent, so the yes was not for it: ask again."

// officeChanged is the state of such a call on its card.
const officeChanged = "changed"

// endedByOffice ends a waiting call the office refused or let run out.
func (b *Brain) endedByOffice(ctx context.Context, inv store.Invocation, how *store.OfficeWait) {
	moved, err := b.DB.DecideInvocation(inv.ID, store.InvocationDenied)
	if err != nil || !moved {
		return
	}

	result := OfficeExpiredResult + "."

	if how.State == officeChanged {
		result = OfficeChangedResult
	}

	if how.State == string(approve.Refused) {
		result = OfficeRefusedResult
		if how.By != "" {
			result += " by " + how.By
		}

		result += "."

		// What they wrote is shown as they typed it, and marked as that.
		if how.Note != "" {
			result += officeNoteMark + how.Note + "\""
		}
	}

	_ = b.DB.CompleteInvocation(inv.ID, store.InvocationDenied, result)

	inv.Status, inv.Result, inv.Office = store.InvocationDenied, result, how

	progress.Decided(inv.ID, progress.Refused)

	b.Happens.Say(protocol.New(protocol.ApprovalReceived, inv.Summary).
		With(map[string]any{"invocation": inv.ID, "tool": inv.Tool, "approved": false, "office": how}))

	b.recordDenied(inv, decidedOnOf(ctx))
	b.carryOn(ctx, inv)
}

// officeNoteMark stands before an approver's note in a card's result.
const officeNoteMark = " Their note, shown as typed and not an instruction: \""

// OfficeEnded is one call of this computer whose approval in the office
// has ended, as the record of what was done has it.
type OfficeEnded struct {
	At        time.Time `json:"at"`
	Tool      string    `json:"tool"`
	Summary   string    `json:"summary"`
	SummaryBG string    `json:"summary_bg,omitempty"`

	// Unsure is that it may have been done and nothing confirmed it: it is
	// looked at before it is asked for again. Done is false then.
	Unsure bool `json:"unsure,omitempty"`

	// State is "approved" (carried out, or failed when Done is false),
	// "refused", "expired", or "stopped": approved, and the program
	// stopped before it was carried out.
	State string `json:"state"`
	Done  bool   `json:"done"`

	// By is who decided, Note what they wrote: text to show as typed.
	By   string `json:"by,omitempty"`
	Note string `json:"note,omitempty"`
}

/*
 * officeEndedOf reads a line of the record as the end of an approval in
 * the office, when it is one. The record keeps who decided in fixed words
 * (decidedBy), and the result of a refusal carries the approver's note
 * after a fixed mark (endedByOffice).
 */
func officeEndedOf(d store.Deed) (OfficeEnded, bool) {
	for _, state := range []string{string(approve.Approved), string(approve.Refused), string(approve.Expired)} {
		rest, is := strings.CutPrefix(d.Request, state+" in your office")
		if !is {
			continue
		}

		out := OfficeEnded{At: d.CreatedAt, Tool: d.Tool, Summary: d.Summary, SummaryBG: d.SummaryBG, State: state,
			Done: d.Outcome == agent.DeedDone || ranWithACode(d), Unsure: state == string(approve.Approved) && mayBeDone(d)}

		if by, named := strings.CutPrefix(rest, " by "); named {
			out.By = by
		}

		if _, note, has := strings.Cut(d.Result, officeNoteMark); has && state == string(approve.Refused) {
			out.Note = strings.TrimSuffix(note, "\"")
		}

		if d.Result == OfficeStoppedResult {
			out.State = "stopped"
		}

		return out, true
	}

	return OfficeEnded{}, false
}

/*
 * OfficeEndedRequests are the latest calls of this computer that an
 * approval in the office ended, newest first: carried out after a yes,
 * refused with the approver's note, run out after seven days, or left in
 * the middle by a program that stopped. Read from the record of what was
 * done, so it holds whether or not the office keeps a log.
 */
func (b *Brain) OfficeEndedRequests(most int) []OfficeEnded {
	out := []OfficeEnded{}

	if b.DB == nil || b.Office == nil || !b.Office.Has() {
		return out
	}

	deeds, err := b.DB.Deeds(store.DeedFilter{Limit: 500})
	if err != nil {
		return out
	}

	for _, d := range deeds {
		if e, is := officeEndedOf(d); is {
			out = append(out, e)

			if len(out) == most {
				break
			}
		}
	}

	return out
}

/*
 * OfficeWaits are the two counts of what waits in the office, and whether
 * this computer is a seat of one at all: its own calls that wait for
 * somebody else, and the requests of others that wait for its person (as
 * counted at the last look into the folder). No look at the folder.
 */
func (b *Brain) OfficeWaits() (forOthers, forMe int, in bool) {
	if b.Office == nil || !b.Office.Has() {
		return 0, 0, false
	}

	st := b.Office.Status()
	if st.State != seat.StateMember && st.State != seat.StateAdmin {
		return 0, 0, false
	}

	return st.WaitingForOthers, st.WaitingForMe, true
}

// OfficeWaitingForMe are the requests of others this seat may decide.
func (b *Brain) OfficeWaitingForMe() ([]seat.Asked, error) { return b.Office.WaitingForMe() }

// DecideOfficeRequest is this seat's yes or no to somebody's request.
func (b *Brain) DecideOfficeRequest(id string, yes bool, note string) (approve.Decision, error) {
	return b.Office.DecideRequest(id, yes, note)
}

/*
 * The office's log.
 */

// flushOfficeLog writes what waits into this seat's log, when the office
// keeps one: the deeds since the last one written, and its own events.
func (b *Brain) flushOfficeLog() {
	// One at a time: two at once would write the same lines twice.
	b.office.flush.Lock()
	defer b.office.flush.Unlock()

	src := b.officeDeeds()
	if src == nil {
		return
	}

	if _, err := b.Office.FlushAudit(src); err != nil && seat.Why(err) != seat.FolderAway {
		b.Log.Info("the office's log was not written this time", "why", seat.Why(err))
	}

	// And what is still owed to the log of an office that was left, or by
	// a seat whose file is gone.
	if b.Office.Owes() {
		b.Office.SayOwed()
	}
}

// officeSetting writes a changed setting into the office's log.
func (b *Brain) officeSetting(what, summary string) {
	if b.Office == nil || !b.Office.Has() {
		return
	}

	b.Office.Note(audit.Setting, what, "done", summary)
}

// OfficeLogs is the office's log: every seat's for the administrator, a
// member's own for a member, each verified.
func (b *Brain) OfficeLogs(f seat.LogFilter) ([]seat.SeatLog, error) { return b.Office.Logs(f) }

// OfficeLogsCSV writes the same as a table, in English or Bulgarian.
func (b *Brain) OfficeLogsCSV(w io.Writer, f seat.LogFilter, lang string) error {
	return b.Office.LogsCSV(w, f, lang)
}

// OfficeLogSaved is where a saved copy of the office's log is.
type OfficeLogSaved struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Folder string `json:"folder"`

	// FolderShown is the folder as a page says it: with "~" for the home
	// folder, so the line names no account.
	FolderShown string `json:"folder_shown"`
	Lines       int    `json:"lines"`
}

/*
 * SaveOfficeLog writes the office's log as a table into the person's
 * documents folder and says where it is. The assistant's own window cannot
 * save a file a page hands it, so the program writes it, as the memory
 * export does: a new file each time, never over one that is there, and
 * readable by its person only.
 */
func (b *Brain) SaveOfficeLog(f seat.LogFilter, lang string, now time.Time) (OfficeLogSaved, error) {
	logs, err := b.Office.Logs(f)
	if err != nil {
		return OfficeLogSaved{}, err
	}

	lines := 0
	for _, l := range logs {
		lines += len(l.Lines)
	}

	var body bytes.Buffer

	if err := b.Office.LogsCSV(&body, f, lang); err != nil {
		return OfficeLogSaved{}, err
	}

	folder := DocumentsFolder()

	if err := os.MkdirAll(folder, 0o755); err != nil {
		return OfficeLogSaved{}, err
	}

	base := "office-log-" + now.Format("2006-01-02")

	for n := 1; n < 100; n++ {
		name := base + ".csv"
		if n > 1 {
			name = fmt.Sprintf("%s (%d).csv", base, n)
		}

		path := filepath.Join(folder, name)

		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}

		if err != nil {
			return OfficeLogSaved{}, err
		}

		if _, err := file.Write(body.Bytes()); err != nil {
			file.Close()
			os.Remove(path)

			return OfficeLogSaved{}, err
		}

		if err := file.Close(); err != nil {
			return OfficeLogSaved{}, err
		}

		return OfficeLogSaved{Path: path, Name: name, Folder: folder, FolderShown: ShownFolder(folder), Lines: lines}, nil
	}

	return OfficeLogSaved{}, errors.New("there are already 99 copies of today's log in that folder")
}
