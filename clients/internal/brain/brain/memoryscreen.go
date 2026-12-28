package brain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/rules"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/brain/undo"
)

/*
 * The Memory screen (1.6, interface 2.0 step 3): what it knows, each fact
 * with where it came from; correcting and forgetting (and bringing back
 * what was forgotten); writing the whole memory out to a file; and what it
 * did, each with whether it can be taken back, with Put back for a file the
 * program kept the previous version of. Everything here is the program's
 * own record, never the model's account of itself.
 */

// Where a fact came from, as the screen groups it.
const (
	FromYou          = "you"
	FromConversation = "conversation"
	FromDocument     = "document"
	FromProject      = "project"
	FromSite         = "site"
)

// fromYou marks a fact its person wrote on the Memory screen (a correction),
// in front of where the corrected fact had come from.
const fromYou = store.CorrectedFrom

// MemoryRow is one believed fact with its source in parts the page can say
// in either language.
type MemoryRow struct {
	store.MemoryFact

	// ContentBG is a fact it wrote itself, of a file or the browser, as it
	// reads in Bulgarian; empty for somebody's own words.
	ContentBG string `json:"content_bg,omitempty"`

	// From is FromYou, FromConversation, FromDocument, FromProject or FromSite.
	From string `json:"from"`

	// Name is the file, folder or site it came from; empty for a conversation.
	Name string `json:"name,omitempty"`

	// Where is the file or folder on this computer, for opening its folder.
	Where string `json:"where,omitempty"`
}

// SourceOf says where a fact came from, from the source it was stored with.
func SourceOf(f store.MemoryFact) (from, name, where string) {
	source := strings.TrimSpace(f.Source)

	// Corrected by its person: from them, about the place it came from.
	if inner, found := strings.CutPrefix(source, fromYou); found {
		_, name, where := SourceOf(store.MemoryFact{Source: inner})

		return FromYou, name, where
	}

	kind, rest, _ := strings.Cut(source, ":")

	switch kind {
	case "document", "reading":
		path := learning.Resolve(rest)

		return FromDocument, filepath.Base(path), path

	case "project":
		path := learning.Resolve(rest)

		return FromProject, filepath.Base(path), path

	case "browser":
		if rest == "__ranking__" {
			rest = ""
		}

		return FromSite, rest, ""
	}

	return FromConversation, "", ""
}

// MemoryFacts is every believed fact with its source, newest first; with
// ids, only those.
func (b *Brain) MemoryFacts(ids ...int64) ([]MemoryRow, error) {
	facts, err := b.DB.BelievedFacts(ids...)
	if err != nil {
		return nil, err
	}

	out := make([]MemoryRow, 0, len(facts))

	for _, f := range facts {
		from, name, where := SourceOf(f)
		out = append(out, MemoryRow{MemoryFact: f, ContentBG: learning.InBulgarian(f.Source, f.Content), From: from, Name: name, Where: where})
	}

	return out, nil
}

// ErrNoSuchFact is a fact that is not (or no longer) believed.
var ErrNoSuchFact = errors.New("that is no longer in memory")

// ForgetFact stops a fact being believed, so that it can be brought back.
func (b *Brain) ForgetFact(id int64) error {
	done, err := b.DB.ForgetBelieved(id)
	if err != nil {
		return err
	}

	if !done {
		return ErrNoSuchFact
	}

	return nil
}

// BringBackFact undoes ForgetFact, and nothing else.
func (b *Brain) BringBackFact(id int64) error {
	done, err := b.DB.BringBackForgotten(id)
	if err != nil {
		return err
	}

	if !done {
		return errors.New("only something forgotten here can be brought back")
	}

	// Its document may have gone with the office since: it comes back with
	// the document then, and is not believed before.
	b.forgetOfficeStrays()

	if believed, err := b.DB.Believed(id); err != nil || !believed {
		return errors.Join(ErrNoSuchFact, err)
	}

	return nil
}

// MostFactWords is the longest correction taken, in characters.
const MostFactWords = 1000

// ErrNoMeaningModel is a correction that cannot be kept findable.
var ErrNoMeaningModel = errors.New("no model for finding things by meaning is ready, so the correction was not stored")

/*
 * CorrectFact replaces a fact's wording with its person's. The new fact is
 * found by meaning like every other, so it is embedded first; without a
 * model for that nothing is changed and it says so. The old wording stays
 * behind the new one (store.CorrectFact).
 */
func (b *Brain) CorrectFact(ctx context.Context, id int64, text string) (int64, error) {
	text = strings.TrimSpace(text)

	if text == "" {
		return 0, errors.New("write how it should read")
	}

	if utf8.RuneCountInString(text) > MostFactWords {
		return 0, fmt.Errorf("at most %d characters", MostFactWords)
	}

	facts, err := b.DB.BelievedFacts(id)
	if err != nil {
		return 0, err
	}

	if len(facts) == 0 {
		return 0, ErrNoSuchFact
	}

	if facts[0].Content == text {
		return id, nil
	}

	// The embedder a lesson is stored with, so a correction sits beside
	// what was promoted.
	if b.Learner == nil || b.Learner.Curator.Embedder == nil {
		return 0, ErrNoMeaningModel
	}

	// Asked and stored in one hold: the memory does not change its model
	// between the two.
	defer b.holdTheMemory()()

	vec, err := b.Learner.Curator.Embedder.Embed(ctx, text)
	if err != nil || len(vec) == 0 {
		return 0, ErrNoMeaningModel
	}

	newID, ok, err := b.DB.CorrectFact(id, text, fromYou+strings.TrimPrefix(facts[0].Source, fromYou), vec)
	if err != nil {
		return 0, err
	}

	if !ok {
		return 0, ErrNoSuchFact
	}

	return newID, nil
}

/* ---------- writing the memory out ---------- */

// Exported is where the memory was written, and how much of it.
type Exported struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Facts int    `json:"facts"`
}

/*
 * ExportMemory writes every believed fact with its source into a new file
 * in its person's documents folder: Markdown, readable without the program,
 * in the page's language. A new file only (never over another), readable
 * by its owner alone: it is their memory.
 */
func (b *Brain) ExportMemory(lang string, now time.Time) (Exported, error) {
	rows, err := b.MemoryFacts()
	if err != nil {
		return Exported{}, err
	}

	folder := DocumentsFolder()

	if err := os.MkdirAll(folder, 0o755); err != nil {
		return Exported{}, err
	}

	base := "PN Scripts Assistant memory " + now.Format("2006-01-02")
	if lang == "bg" {
		base = "Памет на асистента " + now.Format("2006-01-02")
	}

	body := []byte(MemoryMarkdown(rows, lang, now))

	for n := 1; n < 100; n++ {
		name := base + ".md"
		if n > 1 {
			name = fmt.Sprintf("%s (%d).md", base, n)
		}

		path := filepath.Join(folder, name)

		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}

		if err != nil {
			return Exported{}, err
		}

		if _, err := f.Write(body); err != nil {
			f.Close()
			os.Remove(path)

			return Exported{}, err
		}

		if err := f.Close(); err != nil {
			return Exported{}, err
		}

		return Exported{Path: path, Name: name, Facts: len(rows)}, nil
	}

	return Exported{}, errors.New("there are already 99 exports of today in that folder")
}

// MemoryMarkdown is the exported file's text.
func MemoryMarkdown(rows []MemoryRow, lang string, now time.Time) string {
	say := func(en, bg string) string {
		if lang == "bg" {
			return bg
		}

		return en
	}

	var b strings.Builder

	b.WriteString(say("# What PN Scripts Assistant remembers\n\n", "# Какво помни асистентът\n\n"))
	fmt.Fprintf(&b, say("Written out on %s. %d facts, newest first, each with where it came from.\n\n",
		"Изнесено на %s. Фактите са %d, най-новите първи, всеки с източника си.\n\n"),
		now.Format("02.01.2006, 15:04"), len(rows))

	for _, r := range rows {
		said := r.Content
		if lang == "bg" && r.ContentBG != "" {
			said = r.ContentBG
		}

		content := strings.ReplaceAll(strings.TrimSpace(said), "\n", "\n  ")

		fmt.Fprintf(&b, "- %s\n  %s\n", content, factLine(r, lang))
	}

	return b.String()
}

func factLine(r MemoryRow, lang string) string {
	bg := lang == "bg"

	var from string

	switch r.From {
	case FromYou:
		from = map[bool]string{false: "from you", true: "от вас"}[bg]
	case FromDocument, FromProject:
		from = map[bool]string{false: "from ", true: "от "}[bg] + "„" + r.Name + "“"
		if !bg {
			from = "from \"" + r.Name + "\""
		}
	case FromSite:
		from = map[bool]string{false: "from the site ", true: "от сайта "}[bg] + r.Name
	default:
		from = map[bool]string{false: "from a conversation", true: "от разговор"}[bg]
	}

	parts := []string{from, r.CreatedAt.Local().Format("02.01.2006")}

	if r.Used > 0 {
		if bg {
			parts = append(parts, fmt.Sprintf("ползвано %d %s", r.Used, map[bool]string{true: "път", false: "пъти"}[r.Used == 1]))
		} else {
			parts = append(parts, fmt.Sprintf("used %d %s", r.Used, map[bool]string{true: "time", false: "times"}[r.Used == 1]))
		}
	}

	return strings.Join(parts, " · ")
}

/*
 * DocumentsFolder is where a person keeps their documents: the folder the
 * desktop names (XDG_DOCUMENTS_DIR in user-dirs.dirs, "Документи" on a
 * Bulgarian desktop), else Documents in the home folder, else the home
 * folder itself.
 */
func DocumentsFolder() string {
	home, err := account.Home()
	if err != nil || home == "" {
		return os.TempDir()
	}

	config := account.Env("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}

	if raw, err := os.ReadFile(filepath.Join(config, "user-dirs.dirs")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			value, found := strings.CutPrefix(strings.TrimSpace(line), "XDG_DOCUMENTS_DIR=")
			if !found {
				continue
			}

			value = strings.Trim(value, `"`)
			value = strings.Replace(value, "$HOME", home, 1)

			if filepath.IsAbs(value) && filepath.Clean(value) != filepath.Clean(home) {
				if info, err := os.Stat(value); err == nil && info.IsDir() {
					return value
				}
			}
		}
	}

	if info, err := os.Stat(filepath.Join(home, "Documents")); err == nil && info.IsDir() {
		return filepath.Join(home, "Documents")
	}

	return home
}

/* ---------- what it did ---------- */

// The kinds of action the screen filters by, each a fixed list of tools.
var actionKinds = map[string][]string{
	"files": {"write_file", "edit_file", "edit_document", "write_document", "put_it_back",
		"translate_document", "make_subtitles"},
	"mail": {"draft_reply", "send_draft", "send_email", "read_email", "read_mailbox", "mail_digest"},
	"reminders": {"remind_me", "forget_reminder", "list_reminders", "put_in_the_diary",
		"change_the_diary", "what_is_on"},
}

// ActionKinds are the filters the screen offers besides everything.
func ActionKinds() []string { return []string{"files", "mail", "reminders"} }

// readsOnly are calls that only read: the screen says nothing was changed.
// Only names that cannot write anything, the assistant's own records included.
func readsOnly(tool string) bool {
	switch tool {
	case "read_file", "read_document", "read_email", "read_mailbox", "read_a_page", "list_directory",
		"list_drives", "list_reminders", "list_programs", "list_windows", "list_models",
		"search_files", "what_is_on", "what_you_know", "mail_digest", "look_at_screen":
		return true
	}

	return false
}

// The ways a file the program kept a copy of can stand.
const (
	// UndoReady: Put back restores the version before this change.
	UndoReady = "ready"

	// UndoLater: the file was changed again by the program afterwards;
	// putting this one back would undo that too, so it is not offered.
	UndoLater = "later"

	// UndoGone: the kept copy is no longer kept (older than two weeks, or
	// beyond the last sixty changes).
	UndoGone = "gone"
)

// LoggedAction is one line of "What I did".
type LoggedAction struct {
	ID        int64  `json:"id"`
	Tool      string `json:"tool"`
	Summary   string `json:"summary"`
	SummaryBG string `json:"summary_bg,omitempty"`
	Outcome   string `json:"outcome"`

	// Result is how a command ended when that is only a code.
	Result string `json:"result,omitempty"`

	At time.Time `json:"at"`

	// TakenBack is tools.Undone, tools.NotUndone or "" (nothing claimed).
	TakenBack string `json:"taken_back,omitempty"`

	// Undo is UndoReady, UndoLater or UndoGone for a file kept first.
	Undo string `json:"undo,omitempty"`

	// File is the name (not the path) of the file a Put back restores.
	File string `json:"file,omitempty"`

	ReadOnly  bool   `json:"read_only,omitempty"`
	Leaves    bool   `json:"leaves,omitempty"`
	Draft     bool   `json:"draft,omitempty"`
	DecidedOn string `json:"decided_on,omitempty"`
	Program   bool   `json:"program,omitempty"`
}

// ActionsLog is what it did, newest first: one kind ("" for all) and one
// conversation (0 for all).
func (b *Brain) ActionsLog(kind string, conversation int64, limit int) ([]LoggedAction, error) {
	f := store.DeedFilter{Conversation: conversation, Limit: limit}

	if kind != "" {
		tools, ok := actionKinds[kind]
		if !ok {
			return nil, fmt.Errorf("there is no kind %q", kind)
		}

		f.Tools = tools
	}

	deeds, err := b.DB.Deeds(f)
	if err != nil {
		return nil, err
	}

	changes := undo.List(b.Root)
	out := make([]LoggedAction, 0, len(deeds))

	for _, d := range deeds {
		out = append(out, b.logged(d, changes))
	}

	return out, nil
}

func (b *Brain) logged(d store.Deed, changes []undo.Change) LoggedAction {
	a := LoggedAction{
		ID: d.ID, Tool: d.Tool, Summary: d.Summary, SummaryBG: d.SummaryBG, Outcome: d.Outcome, At: d.CreatedAt,
		Leaves: d.Leaves != "", DecidedOn: d.DecidedOn, Program: d.AskedBy != "",
	}

	done := d.Outcome == agent.DeedDone

	switch {
	case d.Touched != "" && done:
		a.TakenBack = tools.Undone
		a.File = filepath.Base(d.Touched)
		_, a.Undo = changeOf(d, changes)

	case done && d.Changes:
		if b.Agent != nil && b.Agent.Registry != nil {
			if t, ok := b.Agent.Registry.Get(d.Tool); ok {
				args := json.RawMessage(d.Asked)
				if !json.Valid(args) {
					args = json.RawMessage(`{}`)
				}

				if tools.TakenBack(t, args) == tools.NotUndone {
					a.TakenBack = tools.NotUndone
				}
			}
		}

		if d.Leaves != "" {
			a.TakenBack = tools.NotUndone
		}

	case done && !d.Changes && d.Leaves == "" && readsOnly(d.Tool):
		a.ReadOnly = true
	}

	a.Draft = done && d.Tool == "draft_reply"

	if first, _, _ := strings.Cut(d.Result, "\n"); d.Outcome == agent.DeedUnknown && strings.HasPrefix(first, "Exited with code ") {
		a.Result = first
	}

	return a
}

// keptBefore is how long before its deed a file's copy may have been kept:
// the copy is taken just before the write and the deed written just after
// it, so a copy older than this belongs to something else.
const keptBefore = 2 * time.Minute

// samePath is one file: exactly, and without regard to case where the
// system's files are named so (Windows, macOS).
func samePath(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}

	return a == b
}

// changeOf is the change kept for a deed that touched a file, and how it
// stands: the newest copy of that very file kept in the two minutes before
// the deed was written down (the copy is kept before the write, the deed
// after it; a later change, a put back among them, is not it).
func changeOf(d store.Deed, changes []undo.Change) (undo.Change, string) {
	var found *undo.Change

	for i := range changes {
		c := changes[i]

		if !samePath(c.Path, d.Touched) {
			continue
		}

		if c.At.After(d.CreatedAt) || c.At.Before(d.CreatedAt.Add(-keptBefore)) {
			continue
		}

		// List is newest first: the first that fits is the newest.
		found = &changes[i]

		break
	}

	if found == nil {
		return undo.Change{}, UndoGone
	}

	for _, c := range changes {
		if samePath(c.Path, d.Touched) {
			if c.ID != found.ID {
				return *found, UndoLater
			}

			break
		}
	}

	return *found, UndoReady
}

// PutBackPlan is what Put back would do, shown before it is done.
type PutBackPlan struct {
	Deed  int64     `json:"deed"`
	File  string    `json:"file"`
	Path  string    `json:"path"`
	New   bool      `json:"new"`
	Bytes int64     `json:"bytes"`
	At    time.Time `json:"at"`
	Undo  string    `json:"undo"`

	// ChangedSince is a file whose time on disk is later than the change:
	// somebody (its person, another program) changed it afterwards. What
	// is there now is kept before it is put back, and the page says so.
	ChangedSince bool `json:"changed_since,omitempty"`
}

// Errors of Put back, each said in plain words by the page.
var (
	ErrNothingToPutBack = errors.New("there is nothing kept to put back for that")
	ErrChangedSince     = errors.New("the file was changed again afterwards, so this is not put back from here")
	ErrPutBackProtected = errors.New("that file is protected: ask in the conversation to put it back, and you will be asked first")
	ErrPutBackOff       = errors.New("putting files back is switched off")
	ErrPutBackRefused   = errors.New("putting files back is refused under Permissions")
)

// PutBackPreview is what Put back would restore for one deed.
func (b *Brain) PutBackPreview(deedID int64) (PutBackPlan, error) {
	d, change, state, err := b.putBackTarget(deedID)
	if err != nil {
		return PutBackPlan{}, err
	}

	plan := PutBackPlan{Deed: d.ID, File: filepath.Base(change.Path), Path: change.Path,
		New: change.New, Bytes: change.Bytes, At: change.At, Undo: state}

	if info, err := os.Stat(change.Path); err == nil && info.ModTime().After(d.CreatedAt.Add(2*time.Second)) {
		plan.ChangedSince = true
	}

	return plan, nil
}

func (b *Brain) putBackTarget(deedID int64) (store.Deed, undo.Change, string, error) {
	deeds, err := b.DB.Deeds(store.DeedFilter{ID: deedID, Limit: 1})
	if err != nil {
		return store.Deed{}, undo.Change{}, "", err
	}

	if len(deeds) != 1 || deeds[0].Touched == "" || deeds[0].Outcome != agent.DeedDone {
		return store.Deed{}, undo.Change{}, "", ErrNothingToPutBack
	}

	change, state := changeOf(deeds[0], undo.List(b.Root))
	if state == UndoGone || !samePath(change.Path, deeds[0].Touched) {
		return deeds[0], change, UndoGone, ErrNothingToPutBack
	}

	return deeds[0], change, state, nil
}

/*
 * PutBackDeed puts back the file one deed changed, as it was before, when
 * its person presses Put back on the Memory screen (on: where it was
 * pressed, store.DecidedOnDevice for a paired device). The press is the
 * yes; every other rule still holds: a protected file is put back only
 * through the conversation, which asks; a switched-off tool, a stopped
 * one and its person's rules refuse it; a file changed again since is not
 * put back from here. What is there now is kept first (undo.PutBack), so
 * the put back is itself on the record and can be taken back.
 */
func (b *Brain) PutBackDeed(ctx context.Context, deedID int64, on string) (PutBackPlan, error) {
	b.putting.Lock()
	defer b.putting.Unlock()

	d, change, state, err := b.putBackTarget(deedID)
	if err != nil {
		return PutBackPlan{}, err
	}

	if state != UndoReady {
		return PutBackPlan{}, ErrChangedSince
	}

	path := d.Touched

	if _, ask := protect.Ask(path); ask {
		return PutBackPlan{}, ErrPutBackProtected
	}

	var tool tools.Tool = tools.PutBack{Root: b.Root}

	args, _ := json.Marshal(map[string]string{"path": path})

	/*
	 * As the conversation's put_it_back would be judged: switched off by
	 * its owner (by name or by what it needs), in a group not switched on,
	 * or refused for good under Permissions. A press is the yes a card
	 * would ask for; it is not a way round a "never".
	 */
	if b.Agent != nil && b.Agent.Registry != nil {
		registered, ok := b.Agent.Registry.Get("put_it_back")
		if !ok || b.Agent.Registry.Hidden("put_it_back") {
			return PutBackPlan{}, ErrPutBackOff
		}

		if b.Agent.OffLimits != nil && b.Agent.OffLimits("put_it_back") {
			return PutBackPlan{}, ErrPutBackOff
		}

		if b.Agent.MayI != nil && b.Agent.MayI("", "put_it_back", true, tools.LevelOf(registered, args)) == permits.Refuse {
			return PutBackPlan{}, ErrPutBackRefused
		}

		tool = registered
	}

	if why := b.stoppedFor(tool); why != "" {
		return PutBackPlan{}, errors.New(why)
	}
	act := agent.ActOf(tool, args, tool.Summarize(args), time.Now())

	if len(act.Actions) > 0 {
		if v := rules.Check(b.LiveRules(), act); v.Stop != nil {
			return PutBackPlan{}, errors.New(agent.StoppedBy(*v.Stop))
		}
	}

	done, err := undo.PutBack(b.Root, change.ID)
	if err != nil {
		return PutBackPlan{}, err
	}

	name := filepath.Base(path)
	summary, summaryBG := "Put "+path+" back the way it was", "Върнах „"+name+"“ в предишния му вид"

	if done.New {
		summary, summaryBG = "Removed "+path+", which I had created", "Премахнах „"+name+"“, който бях създал"
	}

	if _, err := b.DB.AddDeed(store.Deed{
		Tool: "put_it_back", Summary: summary, SummaryBG: summaryBG,
		Asked:   string(args),
		Request: "you pressed Put back on the Memory screen",
		Outcome: agent.DeedDone, Changes: true, DecidedOn: on, Touched: path,
	}); err != nil {
		b.Log.Warn("could not record a put back", "error", err)
	}

	return PutBackPlan{Deed: d.ID, File: name, Path: path, New: done.New, Bytes: done.Bytes, At: done.At, Undo: UndoReady}, nil
}
