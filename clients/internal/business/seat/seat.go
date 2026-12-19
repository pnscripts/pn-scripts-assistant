/*
 * Package seat is one computer's place in an office: what it keeps about
 * the office in its own brain, what it believes of the office folder now,
 * and everything a person does with an office from their own window.
 *
 * The packages beside this one are pure: they read a folder and say what
 * to believe. This one holds the state between two looks at the folder,
 * and decides the three things the pure packages leave to their caller:
 *
 *   - Away. The folder is on a share or a drive, and those vanish. Every
 *     step in the folder is done beside the caller with a time limit, so
 *     a share that hangs is "away" and never a program that hangs. While
 *     the folder is away the last manifest this seat believed keeps
 *     applying; audit lines and approval requests wait here and are
 *     written, in order, when it is back.
 *   - Held. When the manifest found is not believed (office.Believe), it
 *     is not used: the rules of the last believed one go on applying, so
 *     nobody loosens anything by writing into the folder, and nothing NEW
 *     is taken from the folder (no library, no decision of an approver)
 *     until it is believed again.
 *   - Ended. When the licence in the last believed manifest is over by
 *     this computer's clock (licence.Clock, so a clock turned back does
 *     not bring it back), the office's rules, its approval rules and its
 *     audit log stop applying here at once, with or without the folder.
 *
 * The state is one file in the brain's folder, sealed with the brain's key
 * through the Sealer it is given (the seat's private key is in it, and on
 * the computer that started the office the office's own). A plain file
 * where the brain is sealed was not written by this program and is not
 * read at all.
 *
 * A brain copied to a second computer is the same seat twice: both sign
 * with one key, both write the one audit log of that seat (each line
 * follows the last line found in the folder, so the chain holds unless
 * both write in the same moment), and a request held on one is not known
 * to the other. The office counts them as one seat. Nothing here tells
 * the two apart.
 *
 * Nothing in this package is, or may be, offered to the model as a tool.
 */
package seat

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pn-scripts-assistant/internal/business/approve"
	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/licence"
	"pn-scripts-assistant/internal/business/office"
)

// FileName is the state's file in the brain's folder.
const FileName = "office.json"

/*
 * Sealer reads and writes the state's file the way the brain keeps its
 * personal files. The core hands in its vault; this package needs nothing
 * else of the core.
 */
type Sealer interface {
	// Read gives the file's plain bytes and whether it was sealed on
	// disk. A file that is not there is fs.ErrNotExist.
	Read(path string) (plain []byte, sealed bool, err error)

	// Write writes the file, sealed when the brain is.
	Write(path string, plain []byte) error

	// Sealing is whether the brain is sealed now: a plain file is then
	// refused.
	Sealing() bool
}

// The fixed reasons this package gives, beside those of the packages it
// uses (Why gives whichever applies).
const (
	NoOffice      = "office.none"           // this computer is in no office
	HasOffice     = "office.has"            // this computer is in an office already
	NotAdmin      = "office.not_admin"      // only the computer that started the office changes it
	NotMember     = "office.not_member"     // not (or not yet, or no longer) a seat of the office
	OfficeHeld    = "office.held"           // the office is held: Refusal.Held says why
	FolderAway    = "folder.away"           // the office folder cannot be reached now
	FolderTaken   = "folder.taken"          // there is an office in that folder already
	FolderEmpty   = "folder.empty"          // there is no office in that folder
	FolderBad     = "folder.bad"            // not a full path to a folder, or a folder inside the brain
	JoinChanged   = "join.changed"          // the office in the folder is not the one that was shown
	JoinNone      = "join.none"             // nobody with that seat asked to join
	OwnSeat       = "seat.own"              // the admin's own seat is not removed this way
	AdminKeyHere  = "leave.admin_key"       // this computer holds the office's key: leaving ends the office
	MayNotPublish = "library.not_publisher" // this seat may not add to the library
	NoEntry       = "library.no_entry"      // nothing in the library has that id
	NoRequest     = "approval.no_request"   // no waiting request has that id
	NotApprover   = "approval.not_approver" // this seat is not named for that request
	OwnAsk        = "approval.own_request"  // a seat does not decide its own request
	FileDamaged   = "state.damaged"         // the office's file in the brain cannot be read
	FilePlain     = "state.plain"           // a plain file where a sealed one belongs: not read
	Failed        = "office.failed"         // anything else: the words say what

	// Given by the program around this package, through Refused.
	Protected   = "library.protected"   // a file in a place the program protects is not published
	NotAFile    = "library.not_a_file"  // not one ordinary file with a full path
	PrivateOnly = "office.private_only" // the office keeps conversations on this computer
	BadRequest  = "office.bad_request"  // what was sent is not what the step takes
)

// Refused is a refusal with one of the fixed reasons, for the program
// around this package (Why reads it back).
func Refused(key, format string, args ...any) error { return refuse(key, format, args...) }

// ReasonKeys are every reason this package gives, in a fixed order.
func ReasonKeys() []string {
	return []string{
		NoOffice, HasOffice, NotAdmin, NotMember, OfficeHeld, FolderAway, FolderTaken, FolderEmpty, FolderBad,
		JoinChanged, JoinNone, OwnSeat, AdminKeyHere, MayNotPublish, NoEntry, NoRequest, NotApprover, OwnAsk,
		FileDamaged, FilePlain, Failed, Protected, NotAFile, PrivateOnly, BadRequest,
	}
}

// Refusal is why something was not done.
type Refusal struct {
	Key  string
	What string

	// Held is, with OfficeHeld, the office's own reason (office.Held...).
	Held string
}

func (r *Refusal) Error() string { return "office: " + r.What }

func refuse(key, format string, args ...any) error {
	return &Refusal{Key: key, What: fmt.Sprintf(format, args...)}
}

/*
 * Why is the fixed reason in an error from this package or from any of
 * the office's packages; FolderAway for a folder or file that is not
 * there; Failed for anything else; empty for no error.
 */
func Why(err error) string {
	if err == nil {
		return ""
	}

	var r *Refusal
	if errors.As(err, &r) {
		return r.Key
	}

	if key := library.Why(err); key != "" {
		return key
	}

	if key := approve.Why(err); key != "" {
		return key
	}

	var l *licence.Refusal
	if errors.As(err, &l) {
		return l.Key
	}

	var path *fs.PathError
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) || errors.As(err, &path) {
		return FolderAway
	}

	return Failed
}

// HeldWhy is, for an OfficeHeld refusal, the office's own reason.
func HeldWhy(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Held
	}

	return ""
}

// LicenceWhy is, for a refused licence key, the key's own reason.
func LicenceWhy(err error) string {
	var r *office.Refusal
	if errors.As(err, &r) && r.Licence != "" {
		return r.Licence
	}

	return licence.Why(err)
}

// state is what is kept, sealed, in the brain.
type state struct {
	V int `json:"v"`

	Seat    string `json:"seat"`
	Name    string `json:"name"`     // what the person is called in the office
	SeatKey string `json:"seat_key"` // the seat's private key

	// AdminKey is the office's private key, on the computer that started
	// the office and nowhere else.
	AdminKey string `json:"admin_key,omitempty"`

	Pinned     office.Key `json:"pinned"` // the office's public key, as seen at joining
	Folder     string     `json:"folder"`
	OfficeID   string     `json:"office_id"`
	OfficeName string     `json:"office_name"`
	Asked      time.Time  `json:"asked"`

	// Member is whether a believed manifest ever named this seat: a seat
	// that is not named yet waits to be accepted, one that is not named
	// any more was removed.
	Member bool `json:"member"`

	Manifest json.RawMessage `json:"manifest,omitempty"` // the last one believed
	Version  int64           `json:"version"`
	Seen     time.Time       `json:"seen"` // the latest time read off the clock

	// Deeds is the last deed of the brain written to the audit log: the
	// deeds after it wait, so the cursor is their queue.
	Deeds int64 `json:"deeds"`

	// Lines are the office's own events waiting to be written.
	Lines []waitingLine `json:"lines,omitempty"`

	// Requests are the calls of this seat waiting for an approval.
	Requests []Held `json:"requests,omitempty"`

	// Former are the seats this admin removed, with the keys they had,
	// so their logs still verify.
	Former []office.Seat `json:"former,omitempty"`
}

// Keeper is this computer's place in an office.
type Keeper struct {
	// Path is the state's file; empty keeps nothing (a brain with no folder).
	Path string

	// Root is the brain's folder: an office folder inside it is refused.
	Root string

	// Vault seals the state. Nil reads and writes plain files.
	Vault Sealer

	// Now is the clock, time.Now unless a test says.
	Now func() time.Time

	// Secret is told the licence key's text, to keep it out of everything
	// the program writes down. May be nil.
	Secret func(text string)

	// Wait is how long a step in the office folder may take before the
	// folder counts as away; LongWait is the same for bringing files over.
	Wait, LongWait time.Duration

	// Mkdir makes a folder inside the brain (the mirror's). Nil is
	// os.MkdirAll.
	Mkdir func(dir string) error

	mu       sync.Mutex
	loaded   bool
	st       *state
	broken   string // FileDamaged or FilePlain
	manifest *office.Manifest
	lic      licence.Licence
	held     string // why the manifest found is not believed
	heldLic  string
	away     bool
	awayWhy  string
	checked  time.Time

	// forMe is how many requests of others waited for this seat's person
	// at the last look into the folder that counted them.
	forMe int
	saved time.Time // the Seen that is on disk
	shelf []Item    // the library as last read

	has   atomic.Bool
	gate  chan struct{}
	once  sync.Once
	steps atomic.Int64
}

// New is the keeper of the office state in the brain folder root.
func New(root string, vault Sealer) *Keeper {
	k := &Keeper{Root: root, Vault: vault, Now: time.Now}

	if root != "" {
		k.Path = filepath.Join(root, FileName)
	}

	return k
}

func (k *Keeper) now() time.Time {
	if k.Now != nil {
		return k.Now()
	}

	return time.Now()
}

// clock is the time to decide by. Called with mu held and a state.
func (k *Keeper) clock() time.Time {
	use, keep := licence.Clock(k.now(), k.st.Seen)
	k.st.Seen = keep

	return use
}

/*
 * Steps is how many steps in an office folder this keeper has begun: with
 * no office it stays zero for ever, which is what a test of the idle
 * program holds it to.
 */
func (k *Keeper) Steps() int64 { return k.steps.Load() }

// Has is whether this computer keeps an office (or a damaged file of
// one). Cheap: the background round asks it before doing anything.
func (k *Keeper) Has() bool {
	k.mu.Lock()
	k.load()
	k.mu.Unlock()

	return k.has.Load()
}

/*
 * within does a step in the office folder beside the caller and waits for
 * it at most d. One step at a time: a share that hangs holds one
 * goroutine, never one more for every look, and everybody else is told
 * the folder is away. What the step found is read by the caller only when
 * it came back in time.
 */
func (k *Keeper) within(d time.Duration, step func() error) error {
	k.once.Do(func() { k.gate = make(chan struct{}, 1) })
	k.steps.Add(1)

	if d <= 0 {
		d = 15 * time.Second
	}

	limit := time.NewTimer(d)
	defer limit.Stop()

	select {
	case k.gate <- struct{}{}:
	case <-limit.C:
		return refuse(FolderAway, "the office folder does not answer")
	}

	done := make(chan error, 1)

	go func() {
		defer func() { <-k.gate }()

		done <- step()
	}()

	select {
	case err := <-done:
		return err
	case <-limit.C:
		return refuse(FolderAway, "the office folder does not answer")
	}
}

func (k *Keeper) wait() time.Duration {
	if k.Wait > 0 {
		return k.Wait
	}

	return 15 * time.Second
}

func (k *Keeper) longWait() time.Duration {
	if k.LongWait > 0 {
		return k.LongWait
	}

	return 2 * time.Minute
}

// load reads the state once. Called with mu held.
func (k *Keeper) load() {
	if k.loaded {
		return
	}

	k.loaded = true

	if k.Path == "" {
		return
	}

	plain, sealed, err := k.read()
	if errors.Is(err, fs.ErrNotExist) {
		return
	}

	k.has.Store(true)

	if err != nil {
		k.broken = FileDamaged

		return
	}

	// A plain file where a sealed one belongs was not written by this
	// program: nothing in it is read, least of all a key to sign with.
	if !sealed && k.Vault != nil && k.Vault.Sealing() {
		k.broken = FilePlain

		return
	}

	var s state
	if err := json.Unmarshal(plain, &s); err != nil || s.V != 1 || !office.ValidID(s.Seat) || !s.Pinned.Valid() || s.Folder == "" {
		k.broken = FileDamaged

		return
	}

	if _, err := office.PrivateFromText(s.SeatKey); err != nil {
		k.broken = FileDamaged

		return
	}

	k.st, k.saved = &s, s.Seen

	if len(s.Manifest) > 0 {
		if m, err := office.Decode(s.Manifest); err == nil && office.Signed(m, s.Pinned) {
			k.believed(m)
		}
	}
}

func (k *Keeper) read() (plain []byte, sealed bool, err error) {
	if k.Vault != nil {
		return k.Vault.Read(k.Path)
	}

	plain, err = os.ReadFile(k.Path)

	return plain, false, err
}

// believed takes m as the manifest this seat believes. Called with mu
// held; the caller has checked it.
func (k *Keeper) believed(m office.Manifest) {
	k.manifest = &m
	k.lic, _ = licence.Read(m.Licence)

	if k.Secret != nil {
		k.Secret(m.Licence)
	}

	_, in := m.SeatByID(k.st.Seat)
	first := in && !k.st.Member

	if in {
		k.st.Member = true
	}

	k.st.OfficeName, k.st.OfficeID = m.Name, m.OfficeID

	// The first line of a seat's log: it was taken into the office. (The
	// computer that started the office wrote "started" instead.)
	if first && k.st.AdminKey == "" {
		k.note(audit.Office, "joined", "done", "Joined the office "+m.Name, k.now())
	}
}

// save writes the state. Called with mu held.
func (k *Keeper) save() error {
	if k.Path == "" || k.st == nil {
		return nil
	}

	raw, err := json.Marshal(k.st)
	if err != nil {
		return err
	}

	if k.Vault != nil {
		err = k.Vault.Write(k.Path, raw)
	} else {
		err = os.WriteFile(k.Path, raw, 0o600)
	}

	if err != nil {
		return err
	}

	k.saved, k.broken = k.st.Seen, ""
	k.has.Store(true)

	return nil
}

// keep sets m as believed and writes the state down. Called with mu held.
func (k *Keeper) keep(m office.Manifest) error {
	raw, err := office.Encode(m)
	if err != nil {
		return err
	}

	k.believed(m)
	k.st.Manifest, k.st.Version = raw, m.Version

	return k.save()
}

func (k *Keeper) seatKey() ed25519.PrivateKey {
	key, _ := office.PrivateFromText(k.st.SeatKey)

	return key
}

// Applied is what of the office applies on this computer now.
type Applied struct {
	Office    string // the office's name
	Seat      office.Seat
	Rules     office.Rules
	Approvals []office.Approval
	Roster    []office.Seat
}

/*
 * Applied is what of the office applies here now, or nil: no office, not
 * (or no longer) a seat of it, or its licence over. It needs no folder:
 * the last believed manifest is asked, with the clock.
 */
func (k *Keeper) Applied() *Applied {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.load()

	return k.applied()
}

func (k *Keeper) applied() *Applied {
	if k.st == nil || k.manifest == nil || k.held == office.HeldEnded {
		return nil
	}

	me, in := k.manifest.SeatByID(k.st.Seat)
	if !in || !licence.Decide(k.lic, k.clock()).Works {
		return nil
	}

	m := k.manifest

	return &Applied{
		Office: m.Name, Seat: me, Rules: m.Rules,
		Approvals: append([]office.Approval{}, m.Approvals...), Roster: append([]office.Seat{}, m.Roster...),
	}
}

// The states a page says.
const (
	StateNone    = "none"
	StateWaiting = "waiting" // asked to join, not accepted yet
	StateMember  = "member"
	StateAdmin   = "admin"   // this computer holds the office's key
	StateRemoved = "removed" // was a seat, and the office does not name it any more
	StateDamaged = "damaged" // the office's file in the brain cannot be used
)

// SeatView is a seat as a page shows it.
type SeatView struct {
	Seat      string      `json:"seat"`
	Name      string      `json:"name"`
	Role      office.Role `json:"role"`
	Publishes bool        `json:"publishes"`
	Added     time.Time   `json:"added"`
	Me        bool        `json:"me,omitempty"`
}

// LicenceView is the licence as a page shows it: never the key.
type LicenceView struct {
	ID      string         `json:"id"`
	Company string         `json:"company"`
	Seats   int            `json:"seats"`
	From    string         `json:"from"`
	Until   string         `json:"until"`
	Test    bool           `json:"test,omitempty"`
	End     string         `json:"end"` // the last characters of the key
	Status  licence.Status `json:"status"`
}

// Status is everything about the office a page shows without a look at
// the folder.
type Status struct {
	State string `json:"state"`

	// Why is, when damaged, the fixed reason (FileDamaged, FilePlain).
	Why string `json:"why,omitempty"`

	// Held is why the office is held, when it is: the manifest found in
	// the folder is not believed, or the licence is over. HeldLicence is
	// the licence's own reason beside office.HeldLicence.
	Held        string `json:"held,omitempty"`
	HeldLicence string `json:"held_licence,omitempty"`

	// Applies is whether the office's rules apply on this computer now.
	Applies bool `json:"applies"`

	Folder string `json:"folder,omitempty"`

	// Reach is "reachable" or "away"; AwayWhy is FolderAway or FolderEmpty.
	Reach   string `json:"reach,omitempty"`
	AwayWhy string `json:"away_why,omitempty"`

	OfficeID    string       `json:"office_id,omitempty"`
	Office      string       `json:"office,omitempty"`
	Fingerprint string       `json:"fingerprint,omitempty"`
	Licence     *LicenceView `json:"licence,omitempty"`

	Seats   int `json:"seats"`    // taken
	SeatsOf int `json:"seats_of"` // of the licence

	Me     *SeatView  `json:"me,omitempty"`
	MyName string     `json:"my_name,omitempty"`
	MySeat string     `json:"my_seat,omitempty"`
	Roster []SeatView `json:"roster"`

	Rules     office.Rules      `json:"rules"`
	Approvals []office.Approval `json:"approvals"`

	Version int64     `json:"version,omitempty"`
	Changed time.Time `json:"changed,omitempty"`
	Checked time.Time `json:"checked,omitempty"`

	// WaitingLines and WaitingRequests are what waits here for the folder:
	// log lines and requests not written into it yet.
	WaitingLines    int `json:"waiting_lines"`
	WaitingRequests int `json:"waiting_requests"`

	/*
	 * What waits for a person, each under its own name.
	 *
	 * WaitingForOthers are this computer's calls that wait for somebody
	 * else in the office to approve them, whether the request has reached
	 * the folder yet or not. WaitingForMe are the requests of others that
	 * wait for this seat's person, as counted at the last look into the
	 * folder (a round, the page's list, a decision here).
	 */
	WaitingForOthers int `json:"waiting_for_others"`
	WaitingForMe     int `json:"waiting_for_me"`
}

// Status is the office as this computer knows it now.
func (k *Keeper) Status() Status {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.load()

	return k.status()
}

func (k *Keeper) status() Status {
	st := Status{
		State: StateNone, Roster: []SeatView{}, Approvals: []office.Approval{},
		Rules: office.Rules{Text: []office.RuleText{}, GroupsOff: []string{}},
	}

	if k.broken != "" {
		st.State, st.Why = StateDamaged, k.broken

		return st
	}

	if k.st == nil {
		return st
	}

	s := k.st
	st.Folder, st.OfficeID, st.Office, st.MyName, st.MySeat = s.Folder, s.OfficeID, s.OfficeName, s.Name, s.Seat
	st.Fingerprint, st.Checked = office.Fingerprint(s.Pinned), k.checked
	st.Reach, st.Held, st.HeldLicence = "reachable", k.held, k.heldLic

	if k.away {
		st.Reach, st.AwayWhy = "away", k.awayWhy
	}

	for _, h := range s.Requests {
		if !h.Written {
			st.WaitingRequests++
		}
	}

	st.WaitingLines = len(s.Lines)
	st.WaitingForOthers = len(s.Requests)

	// Nothing waits for a seat the office does not apply to.
	if k.applied() != nil {
		st.WaitingForMe = k.forMe
	}

	st.State = StateWaiting
	if s.Member {
		st.State = StateRemoved
	}

	if m := k.manifest; m != nil {
		now := k.clock()
		works := licence.Decide(k.lic, now)

		st.Licence = &LicenceView{
			ID: k.lic.ID, Company: k.lic.Company, Seats: k.lic.Seats, From: k.lic.From, Until: k.lic.Until,
			Test: k.lic.Test, End: licence.End(m.Licence), Status: works,
		}

		// Over by this computer's clock, whatever the folder says.
		if st.Held == "" && !works.Works {
			st.Held = office.HeldEnded
			if works.State == licence.NotYet {
				st.Held = office.HeldNotYet
			}
		}

		st.Seats, st.SeatsOf = len(m.Roster), k.lic.Seats
		st.Version, st.Changed = m.Version, m.Changed
		st.Rules, st.Approvals = m.Rules, append(st.Approvals, m.Approvals...)

		if st.Rules.Text == nil {
			st.Rules.Text = []office.RuleText{}
		}

		if st.Rules.GroupsOff == nil {
			st.Rules.GroupsOff = []string{}
		}

		for _, seat := range m.Roster {
			v := SeatView{Seat: seat.Seat, Name: seat.Name, Role: seat.Role, Publishes: seat.Publishes, Added: seat.Added, Me: seat.Seat == s.Seat}
			st.Roster = append(st.Roster, v)

			if v.Me {
				me := v
				st.Me, st.State = &me, StateMember
			}
		}
	}

	if s.AdminKey != "" && st.Me != nil {
		st.State = StateAdmin
	}

	st.Applies = k.applied() != nil

	return st
}

// cleanFolder is the office folder as typed, or why it will not do.
func (k *Keeper) cleanFolder(typed string) (string, error) {
	folder := strings.TrimSpace(typed)

	if folder == "" || !filepath.IsAbs(folder) {
		return "", refuse(FolderBad, "the office folder is a full path, from the top of the disk")
	}

	folder = filepath.Clean(folder)

	if k.Root != "" {
		root := filepath.Clean(k.Root)

		if folder == root || inside(folder, root) || inside(root, folder) {
			return "", refuse(FolderBad, "the office folder is not the assistant's own folder, nor a folder around or inside it")
		}
	}

	return folder, nil
}

func inside(path, base string) bool {
	rel, err := filepath.Rel(base, path)

	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

/*
 * Refresh looks at the office folder once: is it there, and is the
 * manifest in it believed. It reports whether anything a page or the
 * rules depend on changed. With no office it does nothing at all.
 */
func (k *Keeper) Refresh() (changed bool) {
	k.mu.Lock()
	k.load()

	if k.st == nil {
		k.mu.Unlock()

		return false
	}

	folder, pinned, version := k.st.Folder, k.st.Pinned, k.st.Version
	now := k.clock()
	before := k.mark()
	k.mu.Unlock()

	var (
		found office.Manifest
		rerr  error
	)

	err := k.within(k.wait(), func() error {
		if err := office.Reachable(folder); err != nil {
			return err
		}

		found, rerr = office.ReadManifest(folder)

		return nil
	})

	k.mu.Lock()
	defer k.mu.Unlock()

	// Left while the folder was being looked at.
	if k.st == nil || k.st.Folder != folder {
		return true
	}

	k.checked = now

	switch {
	case err != nil:
		k.away, k.awayWhy = true, FolderAway
	case errors.Is(rerr, fs.ErrNotExist):
		k.away, k.awayWhy = true, FolderEmpty
	case rerr != nil:
		k.away, k.awayWhy = false, ""

		if k.held = office.Why(rerr); k.held == "" {
			k.held = office.BadManifest
		}

		k.heldLic = ""
	default:
		k.away, k.awayWhy = false, ""

		if b := office.Believe(found, pinned, version, now); b.OK {
			k.held, k.heldLic = "", ""

			if k.manifest == nil || k.manifest.Sig != found.Sig {
				_ = k.keep(found)
			}
		} else {
			k.held, k.heldLic = b.Why, b.LicenceWhy
		}
	}

	// The clock is written down about once an hour, so a clock turned
	// back after a restart is still seen.
	if k.st.Seen.Sub(k.saved) > time.Hour {
		_ = k.save()
	}

	return before != k.mark()
}

// mark is everything Refresh can change, as one text. Called with mu held.
func (k *Keeper) mark() string {
	sig := ""
	if k.manifest != nil {
		sig = k.manifest.Sig
	}

	return fmt.Sprint(sig, "|", k.held, "|", k.heldLic, "|", k.away, k.awayWhy, "|", k.applied() != nil, "|", k.st != nil && k.st.Member)
}

// ready is the believed manifest and this seat in it, for a step that
// takes something new from the folder or adds to it: refused while the
// office is held, over, or this computer is not a seat of it.
func (k *Keeper) ready() (m office.Manifest, me office.Seat, err error) {
	if k.broken != "" {
		return m, me, refuse(k.broken, "the office's file in the assistant's folder cannot be used")
	}

	if k.st == nil {
		return m, me, refuse(NoOffice, "this computer is in no office")
	}

	if k.held != "" {
		return m, me, &Refusal{Key: OfficeHeld, What: "the office is held (" + k.held + ")", Held: k.held}
	}

	a := k.applied()
	if a == nil {
		if k.manifest != nil {
			if _, in := k.manifest.SeatByID(k.st.Seat); in {
				return m, me, &Refusal{Key: OfficeHeld, What: "the office's licence is over", Held: office.HeldEnded}
			}
		}

		return m, me, refuse(NotMember, "this computer is not a seat of the office")
	}

	return *k.manifest, a.Seat, nil
}
