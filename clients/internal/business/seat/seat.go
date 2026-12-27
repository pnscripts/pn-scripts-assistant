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

	"pn-scripts-assistant/internal/account"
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
	NoOffice       = "office.none"           // this computer is in no office
	HasOffice      = "office.has"            // this computer is in an office already
	NotAdmin       = "office.not_admin"      // only the computer that started the office changes it
	NotMember      = "office.not_member"     // not (or not yet, or no longer) a seat of the office
	OfficeHeld     = "office.held"           // the office is held: Refusal.Held says why
	FolderAway     = "folder.away"           // the office folder cannot be reached now
	FolderTaken    = "folder.taken"          // there is an office in that folder already
	FolderEmpty    = "folder.empty"          // there is no office in that folder
	FolderBad      = "folder.bad"            // not a full path to a folder, or a folder inside the brain
	JoinChanged    = "join.changed"          // the office in the folder is not the one that was shown
	JoinNone       = "join.none"             // nobody with that seat asked to join
	OwnSeat        = "seat.own"              // the admin's own seat is not removed this way
	AdminKeyHere   = "leave.admin_key"       // this computer holds the office's key: leaving ends the office
	MayNotPublish  = "library.not_publisher" // this seat may not add to the library
	NoEntry        = "library.no_entry"      // nothing in the library has that id
	NoRequest      = "approval.no_request"   // no waiting request has that id
	NotApprover    = "approval.not_approver" // this seat is not named for that request
	OwnAsk         = "approval.own_request"  // a seat does not decide its own request
	FolderNotEmpty = "folder.not_empty"      // an office is started in an empty folder
	FolderMoved    = "folder.moved"          // the office folder is not where it was when it was chosen: a link leads elsewhere now
	SeatFormer     = "join.former"           // that seat was removed from the office: its id is not given out again
	FileDamaged    = "state.damaged"         // the office's file in the brain cannot be read
	FilePlain      = "state.plain"           // a plain file where a sealed one belongs: not read
	FileMissing    = "state.missing"         // the office's file is gone from a brain that is a seat of an office
	ReservedName   = "library.reserved"      // a skill named like one of the program's own, or like a tool
	Failed         = "office.failed"         // anything else: the words say what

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
		FolderNotEmpty, FileMissing, ReservedName, FolderMoved, SeatFormer,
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

	Pinned office.Key `json:"pinned"` // the office's public key, as seen at joining
	Folder string     `json:"folder"`

	// Real is where the folder really was when the office was started or
	// joined (every link followed): a folder that is a link to somewhere
	// else later is away, never followed (reach).
	Real string `json:"real,omitempty"`

	// RealID is which folder that was on its disk (folderID): a folder
	// at another place is followed only when it is that very folder, never
	// a copy of it. Absent in what 2.0.0 kept: learned at the next look
	// that finds the folder at Real.
	RealID string `json:"real_id,omitempty"`

	OfficeID   string    `json:"office_id"`
	OfficeName string    `json:"office_name"`
	Asked      time.Time `json:"asked"`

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

	/*
	 * What this seat remembers so that deleting or cutting a file in the
	 * office folder shows (2.0.0, after its review). All of it is absent
	 * from a state written before, which reads as "remembers nothing yet".
	 */

	// LogN and LogHash are the last line this seat wrote into its own
	// log: its next line follows THAT one, whatever the folder holds.
	LogN    int64  `json:"log_n,omitempty"`
	LogHash string `json:"log_hash,omitempty"`

	// SeenLogs are, for whoever reads the logs here, the last line seen
	// of each seat's log: one that is shorter later was cut.
	SeenLogs map[string]audit.Mark `json:"seen_logs,omitempty"`

	// Shelf is the newest entry believed for each place of the library,
	// removals among them: nothing older is taken for a place.
	Shelf library.Memory `json:"shelf,omitempty"`

	// EndSaid is whether the line "the office ended on this seat" was
	// written for the end this seat sees now.
	EndSaid bool `json:"end_said,omitempty"`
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

	// Marker keeps, in the brain's own store, that this brain is a seat
	// of an office (see marker.go). May be nil: nothing is kept then.
	Marker Marker

	// Protected is told a folder (where it really is, links followed) and
	// says whether it is a place the program protects or another brain:
	// no office folder is taken there. May be nil.
	Protected func(real string) bool

	// Leads is where a path really goes, empty when that cannot be told. The
	// program around this package gives its own walk, which follows a junction
	// of Windows as well. Nil is filepath.EvalSymlinks, which does not.
	Leads func(path string) string

	mu     sync.Mutex
	loaded bool
	st     *state
	broken string // FileDamaged, FilePlain or FileMissing

	// fall is what the store's marker says when the state is not whole:
	// the office this brain is a seat of, whose rules keep applying.
	fall      *fallen
	markerRaw []byte

	// doc is the office part of the store's row as last read or written,
	// and owed what is still to be written into the log of an office this
	// computer left (owed.go).
	doc  *marked
	owed []owed

	// reals is where each office folder this keeper goes to really was
	// when it was chosen, and what must be found at another place for the
	// folder to be taken as moved there (reach).
	realMu sync.Mutex
	reals  map[string]place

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

	// inStep and inPiece are a test's: called at the start of every step
	// in the folder, and after every piece of a large file.
	inStep, inPiece atomic.Pointer[func()]

	lane     chan struct{}
	laneOnce sync.Once
	carrying atomic.Pointer[Carry]

	// mirroring guards a look at the library's mirror: one at a time.
	mirroring sync.Mutex

	// badFiles are the entries whose file was not what they say when it
	// was brought over, and when that was found.
	badFiles map[string]time.Time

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

	k.markerLoad()

	// not is a state that is not whole: when the store says this brain is
	// a seat of an office, the keeper fails closed (marker.go).
	not := func(why string) {
		k.fall = k.recall()

		if why == FileMissing && k.fall == nil {
			return
		}

		k.broken = why
		k.has.Store(true)
	}

	plain, sealed, err := k.read()
	if errors.Is(err, fs.ErrNotExist) {
		not(FileMissing)

		return
	}

	if err != nil {
		not(FileDamaged)

		return
	}

	// A plain file where a sealed one belongs was not written by this
	// program: nothing in it is read, least of all a key to sign with.
	if !sealed && k.Vault != nil && k.Vault.Sealing() {
		not(FilePlain)

		return
	}

	var s state
	if err := json.Unmarshal(plain, &s); err != nil || s.V != 1 || !office.ValidID(s.Seat) || !s.Pinned.Valid() || s.Folder == "" {
		not(FileDamaged)

		return
	}

	if _, err := office.PrivateFromText(s.SeatKey); err != nil {
		not(FileDamaged)

		return
	}

	/*
	 * A state that reads well is held against the store's marker: one
	 * that names another seat, key or folder, or holds no manifest of the
	 * office naming this seat, was written over the file by hand. It is
	 * a damaged one, and the rules the store remembers keep applying.
	 */
	if f := k.recall(); f != nil {
		ok, removed := f.agrees(&s)
		if !ok {
			not(FileDamaged)

			return
		}

		// The office removed this seat: nothing holds it any more.
		if removed {
			k.forget()
		}
	}

	k.has.Store(true)
	k.st, k.saved = &s, s.Seen
	k.real(s.Folder, s.Real, s.RealID)

	if len(s.Manifest) > 0 {
		if m, err := office.Decode(s.Manifest); err == nil && office.Signed(m, s.Pinned) {
			if k.taken(m) {
				k.held = office.HeldSeatKey
			}

			k.believed(m)

			// A state from before there was a marker makes one now.
			k.remember()
		}
	}
}

/*
 * mine is this seat in m: the seat with its id AND its key. A roster that
 * gives this seat's id to another key names somebody else (whoever put
 * their own request to join in this seat's place), and this computer is
 * then not in the office, whatever the id says.
 */
func (k *Keeper) mine(m office.Manifest) (office.Seat, bool) {
	in, ok := m.SeatByID(k.st.Seat)

	return in, ok && in.Key == office.KeyOf(k.seatKey())
}

// taken is whether m gives this seat's id to another key.
func (k *Keeper) taken(m office.Manifest) bool {
	in, ok := m.SeatByID(k.st.Seat)

	return ok && in.Key != office.KeyOf(k.seatKey())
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

	_, in := k.mine(m)
	first := in && !k.st.Member

	if in {
		k.st.Member = true
	}

	k.st.OfficeName, k.st.OfficeID = m.Name, m.OfficeID
	k.expect(k.st.Folder, k.st.Pinned, m.OfficeID, m.Version)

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

	if k.manifest != nil {
		k.formerFrom(*k.manifest, m)
	}

	k.believed(m)
	k.st.Manifest, k.st.Version = raw, m.Version

	if err := k.save(); err != nil {
		return err
	}

	k.remember()

	return nil
}

/*
 * formerFrom remembers, on the computer that holds the office's key, every
 * seat of was that next does not name: a seat removed, by a change that
 * came back in time or late, keeps its id for good (Accept) and its log
 * is verified with the key it had. Called with mu held and a state.
 */
func (k *Keeper) formerFrom(was, next office.Manifest) {
	if k.st.AdminKey == "" || was.OfficeID != next.OfficeID {
		return
	}

	for _, seat := range was.Roster {
		if _, still := next.SeatByID(seat.Seat); still {
			continue
		}

		known := false
		for _, gone := range k.st.Former {
			known = known || gone.Seat == seat.Seat
		}

		if !known {
			k.st.Former = append(k.st.Former, seat)
		}
	}
}

func (k *Keeper) seatKey() ed25519.PrivateKey {
	key, _ := office.PrivateFromText(k.st.SeatKey)

	return key
}

// Applied is what of the office applies on this computer now.
type Applied struct {
	Office    string // the office's name
	OfficeID  string
	Seat      office.Seat
	Rules     office.Rules
	Approvals []office.Approval
	Roster    []office.Seat

	// NotWhole is set when the state's file is missing or cannot be used
	// and these are the rules the store remembers: they apply, and nothing
	// can be asked of the office until the state is whole again.
	NotWhole bool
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
	if k.st == nil {
		// Not whole, and the store says whose seat this is: fail closed.
		if f := k.fall; f != nil && licence.Decide(f.lic, f.clock(k.now())).Works {
			me, _ := f.manifest.SeatByID(f.seat)

			return &Applied{
				Office: f.manifest.Name, OfficeID: f.manifest.OfficeID, Seat: me, Rules: f.manifest.Rules, NotWhole: true,
				Approvals: append([]office.Approval{}, f.manifest.Approvals...), Roster: append([]office.Seat{}, f.manifest.Roster...),
			}
		}

		return nil
	}

	if k.manifest == nil || k.held == office.HeldEnded {
		return nil
	}

	me, in := k.mine(*k.manifest)
	if !in || !licence.Decide(k.lic, k.clock()).Works {
		return nil
	}

	m := k.manifest

	return &Applied{
		Office: m.Name, OfficeID: m.OfficeID, Seat: me, Rules: m.Rules,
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

	// Why is, when damaged, the fixed reason (FileDamaged, FilePlain,
	// FileMissing). The office's rules still apply then (Applies) when
	// the brain's store knows this is a seat of one.
	Why string `json:"why,omitempty"`

	// Held is why the office is held, when it is: the manifest found in
	// the folder is not believed, or the licence is over. HeldLicence is
	// the licence's own reason beside office.HeldLicence.
	Held        string `json:"held,omitempty"`
	HeldLicence string `json:"held_licence,omitempty"`

	// Applies is whether the office's rules apply on this computer now.
	Applies bool `json:"applies"`

	Folder string `json:"folder,omitempty"`

	// Reach is "reachable" or "away"; AwayWhy is FolderAway, FolderEmpty or
	// FolderMoved.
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

	// MyKey is the fingerprint of this computer's own seat key: what the
	// administrator's page shows beside this seat's request to join, so
	// the two can be compared before anybody is accepted.
	MyKey string `json:"my_key,omitempty"`

	// Carrying is a large file on its way to or from the folder now.
	Carrying *Carry `json:"carrying,omitempty"`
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

	st.Carrying = k.carrying.Load()

	if k.st != nil {
		if key := k.seatKey(); len(key) > 0 {
			st.MyKey = office.Fingerprint(office.KeyOf(key))
		}
	}

	if k.broken != "" {
		st.State, st.Why = StateDamaged, k.broken

		// What the store remembers: the office, and the rules that go on
		// applying until its person leaves it out loud.
		if f := k.fall; f != nil {
			m := f.manifest

			st.Folder, st.OfficeID, st.Office, st.MyName, st.MySeat = f.folder, m.OfficeID, m.Name, f.name, f.seat
			st.Fingerprint = office.Fingerprint(f.pinned)
			st.Rules, st.Approvals = m.Rules, append(st.Approvals, m.Approvals...)

			if st.Rules.Text == nil {
				st.Rules.Text = []office.RuleText{}
			}

			if st.Rules.GroupsOff == nil {
				st.Rules.GroupsOff = []string{}
			}

			st.Applies = k.applied() != nil
		}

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

			// Only under this seat's own key (mine).
			if v.Me && seat.Key != office.KeyOf(k.seatKey()) {
				v.Me = false
				st.Roster[len(st.Roster)-1].Me = false
			}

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

/*
 * cleanFolder is the office folder as typed, or why it will not do.
 *
 * The rule, decided once and held by a test. The folder is a full path.
 * It is looked at where it really is (every link in it followed), and
 * both the path as typed and the real one must be none of these:
 *
 *   - the brain's own folder, a folder inside it, or a folder around it;
 *   - a place the program protects (keys, passwords, a browser's
 *     profile) or another brain: asked of the program around this
 *     package (Protected), inside such a place too;
 *   - the top of a disk;
 *   - the person's home folder itself (a folder inside it is fine).
 *
 * The office's files are written by every seat, and a folder like that
 * is somebody's own: an office.json there would lie beside their keys,
 * and a link to the brain would make the office's manifest and the
 * state's file one name.
 */
func (k *Keeper) cleanFolder(typed string) (string, error) {
	folder := strings.TrimSpace(typed)

	if folder == "" || !filepath.IsAbs(folder) {
		return "", refuse(FolderBad, "the office folder is a full path, from the top of the disk")
	}

	folder = filepath.Clean(folder)

	// Where it really is. A folder that is not there now is away, which
	// the step that follows says; its path as typed is still held to the
	// rule.
	both := []string{folder}
	if real := k.realOf(folder); real != folder {
		both = append(both, real)
	}

	var roots []string

	if k.Root != "" {
		roots = append(roots, filepath.Clean(k.Root))

		if real := k.realOf(k.Root); real != roots[0] {
			roots = append(roots, real)
		}
	}

	var homes []string

	if home, err := account.Home(); err == nil && filepath.IsAbs(home) {
		homes = append(homes, filepath.Clean(home))

		if real := k.realOf(home); real != homes[0] {
			homes = append(homes, real)
		}
	}

	for _, at := range both {
		for _, root := range roots {
			if at == root || inside(at, root) || inside(root, at) {
				return "", refuse(FolderBad, "the office folder is not the assistant's own folder, nor a folder around or inside it")
			}
		}

		if at == filepath.VolumeName(at)+string(filepath.Separator) || filepath.Dir(at) == at {
			return "", refuse(FolderBad, "the office folder is not the top of a disk")
		}

		for _, home := range homes {
			if at == home {
				return "", refuse(FolderBad, "the office folder is not your home folder itself: make a folder for the office")
			}
		}

		if k.Protected != nil && k.Protected(at) {
			return "", refuse(FolderBad, "the office folder is not a place this program protects, nor another assistant's folder")
		}
	}

	return folder, nil
}

/*
 * realOf is where a path really is: every link in it followed. For a path
 * whose end is not there (yet), the part that is there is followed and
 * the rest put back on it, so "a link to the brain, and a folder in it
 * that does not exist yet" is still seen as inside the brain.
 */
func (k *Keeper) realOf(path string) string {
	if k.Leads != nil {
		if at := k.Leads(path); at != "" {
			return at
		}
	}

	rest := ""

	for at := path; ; {
		if real, err := filepath.EvalSymlinks(at); err == nil {
			return filepath.Join(real, rest)
		}

		up := filepath.Dir(at)
		if up == at {
			return path
		}

		rest, at = filepath.Join(filepath.Base(at), rest), up
	}
}

// whereReally is where a folder that is there really is, every link
// followed; empty when that cannot be told.
func (k *Keeper) whereReally(folder string) string {
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return ""
	}

	if k.Leads != nil {
		return k.Leads(folder)
	}

	return real
}

// real keeps where an office folder really was when it was chosen, and
// which folder that was on its disk (folderID).
func (k *Keeper) real(folder, real, id string) {
	if folder == "" || real == "" {
		return
	}

	k.realMu.Lock()
	defer k.realMu.Unlock()

	if k.reals == nil {
		k.reals = map[string]place{}
	}

	p := k.reals[folder]
	p.real, p.id = real, id
	k.reals[folder] = p
}

/*
 * place is where an office folder really is, and the office that must be
 * found at another place for the folder to be taken as moved there: the
 * office's key, its id, and the version of its manifest last believed.
 */
type place struct {
	real     string
	id       string // folderID of the folder at real
	pinned   office.Key
	officeID string
	version  int64
}

// expect says which office a folder holds, as last believed.
func (k *Keeper) expect(folder string, pinned office.Key, officeID string, version int64) {
	if folder == "" {
		return
	}

	k.realMu.Lock()
	defer k.realMu.Unlock()

	if k.reals == nil {
		k.reals = map[string]place{}
	}

	p := k.reals[folder]
	p.pinned, p.officeID = pinned, officeID
	p.version = max(p.version, version)
	k.reals[folder] = p
}

// placeNow is where k holds that a folder really is now.
func (k *Keeper) placeNow(folder string) string {
	k.realMu.Lock()
	defer k.realMu.Unlock()

	return k.reals[folder].real
}

/*
 * reach is nil when the office folder is there now AND is where it was
 * when it was chosen. The folder's own path may be a link (that one the
 * person chose); where it led then is kept, and a path that leads
 * somewhere else later (the folder renamed on the share and a link put
 * in its place) is FolderMoved: every step asks this before it reads or
 * writes, so nothing goes through such a link.
 *
 * One way to another place is taken (moved): the very folder, renamed or
 * reached at another path, and the link pointed at it. When the folder
 * there is the same folder on its disk (folderID), is one the program
 * would let an office be chosen in, and holds a manifest signed by the
 * office's key, of the same office, no older than the one believed, that
 * place is the folder's place from then on. A link to anything else stays
 * FolderMoved, and so does a copy of the office however current (a backup
 * put back, a snapshot, a copy somebody made): what it holds says nothing
 * of which folder it is, and a removal or a log line written there would
 * never reach the real folder.
 *
 * Asked at the start of a step, not at every file: a link put there in
 * the middle of one step is met by that step.
 */
func (k *Keeper) reach(folder string) error {
	k.realMu.Lock()
	p := k.reals[folder]
	k.realMu.Unlock()

	err := k.reachAt(folder, p.real)
	if Why(err) == FolderMoved && k.moved(folder, p) {
		return nil
	}

	return err
}

// reachAt is reach with no move taken: real is the place kept.
func (k *Keeper) reachAt(folder, real string) error {
	if err := office.Reachable(folder); err != nil {
		return err
	}

	if real == "" {
		return nil
	}

	if now := k.whereReally(folder); now != real {
		return refuse(FolderMoved, "the office folder is not where it was when it was chosen")
	}

	return nil
}

/*
 * movedTo is where the folder is now, when the office at p moved there
 * (reach); empty when it did not.
 */
func (k *Keeper) movedTo(folder string, p place) string {
	if p.real == "" || p.id == "" || p.officeID == "" || !p.pinned.Valid() {
		return ""
	}

	now := k.whereReally(folder)
	if now == "" || now == p.real {
		return ""
	}

	// The very folder, not a copy of it.
	if folderID(now) != p.id {
		return ""
	}

	// Held to the rule a folder is chosen by: never into the brain, a
	// place the program protects, the top of a disk or the home folder.
	if _, err := k.cleanFolder(folder); err != nil {
		return ""
	}

	m, err := office.ReadManifest(folder)
	if err != nil || !office.Signed(m, p.pinned) || m.OfficeID != p.officeID || m.Version < p.version {
		return ""
	}

	// Still the place that was read, and still that folder.
	if k.whereReally(folder) != now || folderID(now) != p.id {
		return ""
	}

	return now
}

// moved takes the folder's new place when the office moved there. The
// state learns it at its next round (settleMove).
func (k *Keeper) moved(folder string, p place) bool {
	now := k.movedTo(folder, p)
	if now == "" {
		return false
	}

	k.realMu.Lock()
	defer k.realMu.Unlock()

	if cur := k.reals[folder]; cur.real == p.real {
		cur.real = now
		k.reals[folder] = cur
	}

	return k.reals[folder].real == now
}

/*
 * settleMove writes down a new place the folder was taken at (reach), and
 * one line in the log that says so. Called with mu held.
 */
func (k *Keeper) settleMove() {
	if k.st == nil || k.st.Real == "" {
		return
	}

	now := k.placeNow(k.st.Folder)
	if now == "" || now == k.st.Real {
		return
	}

	k.st.Real = now
	k.note(audit.Office, "folder moved", "done", "Folder moved: the office folder is reached at another place now, the same office in it", k.now())

	if k.save() == nil {
		k.remember()
	}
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

	type looked struct {
		found office.Manifest
		rerr  error
		real  string
		id    string
	}

	got, err := stepIn(k, k.wait(), func() (looked, error) {
		if err := k.reach(folder); err != nil {
			return looked{}, err
		}

		found, rerr := office.ReadManifest(folder)

		real := k.whereReally(folder)

		return looked{found, rerr, real, folderID(real)}, nil
	}, nil)

	found, rerr := got.found, got.rerr

	k.mu.Lock()
	defer k.mu.Unlock()

	// Left while the folder was being looked at.
	if k.st == nil || k.st.Folder != folder {
		return true
	}

	k.checked = now
	k.settleMove()

	// A state from before the real place was kept learns it now.
	if err == nil && k.st.Real == "" && got.real != "" {
		k.st.Real, k.st.RealID = got.real, got.id
		k.real(folder, got.real, got.id)
		_ = k.save()
	}

	// One from before which folder it was was kept (2.0.0) learns it
	// now, found at its own place.
	if err == nil && k.st.RealID == "" && got.id != "" && got.real == k.st.Real {
		k.st.RealID = got.id
		k.real(folder, got.real, got.id)

		if k.save() == nil {
			k.remember()
		}
	}

	switch {
	case Why(err) == FolderMoved:
		k.away, k.awayWhy = true, FolderMoved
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

		switch b := office.Believe(found, pinned, version, now); {
		case !b.OK:
			k.held, k.heldLic = b.Why, b.LicenceWhy
		case k.taken(found):
			// Signed by the office, and it gives this seat to another
			// key: not taken up. What was believed before goes on.
			k.held, k.heldLic = office.HeldSeatKey, ""
		default:
			k.held, k.heldLic = "", ""

			if k.manifest == nil || k.manifest.Sig != found.Sig {
				_ = k.keep(found)
			}

			// The office names this seat no more: the store stops saying
			// it is a seat of it.
			if _, named := found.SeatByID(k.st.Seat); !named && k.st.Member && k.doc != nil {
				k.forget()
			}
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
			if _, in := k.mine(*k.manifest); in {
				return m, me, &Refusal{Key: OfficeHeld, What: "the office's licence is over", Held: office.HeldEnded}
			}
		}

		return m, me, refuse(NotMember, "this computer is not a seat of the office")
	}

	return *k.manifest, a.Seat, nil
}
