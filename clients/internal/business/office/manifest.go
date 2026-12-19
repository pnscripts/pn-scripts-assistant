/*
 * Package office is an office of PN Scripts Assistant, Business edition:
 * several people's assistants that share rules, a library, approvals and an
 * audit log through ONE FOLDER every one of them can reach (a network share,
 * or a folder the company's own tool keeps in step). There is no server and
 * nothing of it leaves the company.
 *
 * A folder anybody in the office can write to is not something to believe
 * by itself. So everything in it is signed, and this package is the rules
 * of belief:
 *
 *   - The manifest (office.json) says who is in the office, what its rules
 *     are and which licence it runs under. It is signed by the office's
 *     admin key, and a seat believes it only under the admin key that seat
 *     pinned when it joined (Believe).
 *   - Everything else in the folder is signed by the seat that wrote it and
 *     believed only when the believed manifest names that seat.
 *
 * This file is the manifest and what may be done to it. Nothing here reads
 * a clock or a file: every function is given what it needs and gives back
 * a new manifest, which the admin's computer then signs and writes
 * (folder.go). No function here is offered to the model as a tool, and none
 * should be: an office is changed by a person in the assistant's own window.
 */
package office

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"pn-scripts-assistant/internal/business/licence"
)

// Role is what a seat is in its office.
type Role string

const (
	// Admin may approve what a rule leaves to the admin, always publishes
	// to the library and may remove anything from it. Changing the
	// manifest takes the admin KEY, which only the computer that started
	// the office holds: the role alone changes nothing.
	Admin Role = "admin"

	// Approver may decide the requests a rule leaves to "approvers".
	Approver Role = "approver"

	// Member is everybody else.
	Member Role = "member"
)

// Roles are every role, in the order a page offers them.
func Roles() []Role { return []Role{Admin, Approver, Member} }

func validRole(r Role) bool { return r == Admin || r == Approver || r == Member }

/*
 * Actions are what an approval rule can be about. The same six words, in
 * the same order, as the assistant's own rules use for what a call does
 * (rules.Actions in the core): written again here so this package needs
 * nothing of the core, and held equal by a test where the two are wired
 * together.
 */
func Actions() []string {
	return []string{"send", "post", "commit", "files", "purchase", "delete"}
}

// ValidAction reports whether a is one of Actions.
func ValidAction(a string) bool {
	for _, known := range Actions() {
		if a == known {
			return true
		}
	}

	return false
}

// Seat is one person's assistant in the office.
type Seat struct {
	Seat      string    `json:"seat"` // the seat's id
	Name      string    `json:"name"` // what the person is called in the office
	Role      Role      `json:"role"`
	Key       Key       `json:"key"`       // the seat's public key
	Publishes bool      `json:"publishes"` // may add to the shared library
	Added     time.Time `json:"added"`
}

// RuleText is one sentence the office gives every seat's assistant.
type RuleText struct {
	ID     string `json:"id"`
	TextEN string `json:"text_en,omitempty"` // the same in English, when Text is not
	Text   string `json:"text"`
}

// Rules are what the office decides for every seat.
type Rules struct {
	// Text are sentences every seat's assistant is given, after the
	// person's own rules, and the person cannot switch them off.
	Text []RuleText `json:"text"`

	// GroupsOff are tool groups nobody in the office may switch on.
	GroupsOff []string `json:"groups_off"`

	// PrivateOnly is no model outside the computer, for every seat.
	PrivateOnly bool `json:"private_only"`

	// Audit is whether the audit log is kept. The notice a person sees
	// before joining names it.
	Audit bool `json:"audit"`
}

/*
 * Who may approve: the admin, the approvers, or seats named one by one.
 * In the file it is the word "admin", the word "approvers" or a list of
 * seat ids.
 */
type Who struct {
	Role  string   // WhoAdmin or WhoApprovers; empty when Seats are named
	Seats []string // seat ids
}

const (
	WhoAdmin     = "admin"
	WhoApprovers = "approvers"
)

// MarshalJSON writes the word or the list.
func (w Who) MarshalJSON() ([]byte, error) {
	if w.Role != "" {
		return json.Marshal(w.Role)
	}

	seats := w.Seats
	if seats == nil {
		seats = []string{}
	}

	return json.Marshal(seats)
}

// UnmarshalJSON reads the word or the list, and nothing else.
func (w *Who) UnmarshalJSON(raw []byte) error {
	*w = Who{}

	var word string
	if err := json.Unmarshal(raw, &word); err == nil {
		if word != WhoAdmin && word != WhoApprovers {
			return fmt.Errorf("office: who may approve is %q, %q or a list of seats", WhoAdmin, WhoApprovers)
		}

		w.Role = word

		return nil
	}

	var seats []string
	if err := json.Unmarshal(raw, &seats); err != nil || seats == nil {
		return fmt.Errorf("office: who may approve is %q, %q or a list of seats", WhoAdmin, WhoApprovers)
	}

	w.Seats = seats

	return nil
}

// Approval is an approval rule: an action, and who in the office must say
// yes to it when somebody else asks.
type Approval struct {
	ID     string `json:"id"`
	Action string `json:"action"` // one of Actions
	Who    Who    `json:"who"`
	Note   string `json:"note"`
}

/*
 * Manifest is office.json. The order of the fields is the order they are
 * signed in: do not move one.
 */
type Manifest struct {
	V         int        `json:"v"`
	OfficeID  string     `json:"office_id"`
	Name      string     `json:"name"`
	AdminKey  Key        `json:"admin_key"`
	Licence   string     `json:"licence"` // the licence key's text
	Version   int64      `json:"version"` // rises with every change
	Changed   time.Time  `json:"changed"`
	Roster    []Seat     `json:"roster"`
	Rules     Rules      `json:"rules"`
	Approvals []Approval `json:"approvals"`
	Sig       string     `json:"sig"`
}

// Limits on what a manifest may hold. Wide for any real office, and there
// so that a hostile manifest is small whatever it says.
const (
	MaxName      = 80   // runes in the name of an office or a seat
	MaxRuleText  = 1000 // runes in one sentence of the office's rules
	MaxRuleTexts = 50
	MaxGroupsOff = 100
	MaxApprovals = 50
	MaxNote      = 300
	MaxRoster    = 5000
)

// The fixed reasons this package gives. The first group refuses a change
// the admin asked for; the second ("held.") is why a seat does not believe
// the manifest it found.
const (
	SeatsFull   = "seats.full"   // the licence has no free seat
	SeatTaken   = "seat.taken"   // a seat with that id is in the office
	KeyTaken    = "key.taken"    // a seat with that key is in the office
	SeatUnknown = "seat.unknown" // no such seat in the office
	LastAdmin   = "admin.last"   // the office would be left with no admin
	BadJoin     = "join.bad"     // a request to join that is not signed by its own key
	JoinName    = "join.name"    // a request to join whose file is named for another seat
	JoinSwapped = "join.swapped" // the request in the folder is not the one the admin was shown
	BadName     = "name.bad"     // an empty or unprintable name
	BadRole     = "role.bad"
	BadRule     = "rule.bad"
	BadApproval = "approval.bad"
	BadLicence  = "licence.bad" // the licence key is refused; Refusal.Licence says why
	BadManifest = "manifest.bad"
	FileTooBig  = "file.too_big"
	FileLink    = "file.link" // a link where a file or folder of the office belongs
	FileName    = "file.name" // a name that is not a plain file name

	HeldSignature  = "held.signature"   // not signed by the admin key this seat pinned
	HeldRolledBack = "held.rolled_back" // an older manifest than one this seat has seen
	HeldShape      = "held.shape"       // signed, and not what a manifest is
	HeldDuplicate  = "held.duplicate"   // two seats with one id or one key
	HeldLicence    = "held.licence"     // the licence inside is refused
	HeldNotYet     = "held.not_yet"     // the licence has not begun
	HeldEnded      = "held.ended"       // the licence and its days of grace are over
	HeldSeats      = "held.seats"       // more seats than the licence is for

	// HeldSeatKey is a seat's own: the manifest names its seat with a key
	// that is not its key. Somebody else holds that seat.
	HeldSeatKey = "held.seat_key"
)

// ReasonKeys are every reason this package gives, in a fixed order.
func ReasonKeys() []string {
	return []string{
		SeatsFull, SeatTaken, KeyTaken, SeatUnknown, LastAdmin, BadJoin, JoinName, JoinSwapped, BadName, BadRole, BadRule,
		BadApproval, BadLicence, BadManifest, FileTooBig, FileLink, FileName,
		HeldSignature, HeldRolledBack, HeldShape, HeldDuplicate, HeldLicence, HeldNotYet, HeldEnded, HeldSeats, HeldSeatKey,
	}
}

// Refusal is why something was not done. Key is one of the fixed reasons;
// What is a sentence for a log.
type Refusal struct {
	Key     string
	What    string
	Licence string // with BadLicence: the licence's own reason (licence.FindingKeys)
}

func (r *Refusal) Error() string { return "office: " + r.What }

// Why is the fixed reason in an error of this package; empty when the
// error is not one of its refusals (a disk that failed, a folder that is
// away).
func Why(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Key
	}

	return ""
}

func refuse(key, format string, args ...any) error {
	return &Refusal{Key: key, What: fmt.Sprintf(format, args...)}
}

// CleanName is a name as typed, trimmed, or a refusal: empty, too long or
// holding something that is not text.
func CleanName(typed string) (string, error) {
	name := strings.TrimSpace(typed)

	if name == "" || utf8.RuneCountInString(name) > MaxName || !plainText(name) {
		return "", refuse(BadName, "a name is one to %d characters of plain text", MaxName)
	}

	return name, nil
}

// plainText reports whether s is valid text on one line.
func plainText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}

	for _, r := range s {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
			return false
		}
	}

	return true
}

// stamp is a time as every record of an office writes it: UTC, to the
// second. One form, so that what is signed reads back to the same bytes.
func stamp(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }

// Stamp is a time as the records of an office write it.
func Stamp(t time.Time) time.Time { return stamp(t) }

/*
 * Start is the manifest of a new office: its name, the licence it runs
 * under and its first seat, the admin's own. Not yet signed.
 *
 * adminKey is the office's key, which signs every manifest from now on;
 * seatKey is the admin's seat key, which signs what the admin does as a
 * seat (audit lines, library entries) exactly as every other seat's does.
 * Two keys, so the key that can change the office is used for nothing
 * else.
 */
func Start(name, licenceText, adminName string, adminKey, seatKey Key, now time.Time) (Manifest, error) {
	var none Manifest

	officeName, err := CleanName(name)
	if err != nil {
		return none, err
	}

	person, err := CleanName(adminName)
	if err != nil {
		return none, err
	}

	if !adminKey.Valid() || !seatKey.Valid() || adminKey == seatKey {
		return none, refuse(BadManifest, "an office needs an admin key and a seat key, and they are two keys")
	}

	if _, err := usable(licenceText, now); err != nil {
		return none, err
	}

	officeID, err := NewID("o")
	if err != nil {
		return none, err
	}

	seatID, err := NewID("s")
	if err != nil {
		return none, err
	}

	return Manifest{
		V: 1, OfficeID: officeID, Name: officeName, AdminKey: adminKey, Licence: licence.Clean(licenceText),
		Version: 1, Changed: stamp(now),
		Roster:    []Seat{{Seat: seatID, Name: person, Role: Admin, Key: seatKey, Publishes: true, Added: stamp(now)}},
		Rules:     Rules{Text: []RuleText{}, GroupsOff: []string{}, Audit: true},
		Approvals: []Approval{},
	}, nil
}

// usable is the licence in a key that reads and works at now.
func usable(text string, now time.Time) (licence.Licence, error) {
	l, err := licence.Read(text)
	if err != nil {
		return l, &Refusal{Key: BadLicence, What: err.Error(), Licence: licence.Why(err)}
	}

	if st := licence.Decide(l, now); !st.Works {
		return l, &Refusal{Key: BadLicence, What: "the licence does not work today", Licence: st.Why}
	}

	return l, nil
}

// clone is a copy that shares nothing with m, with nothing left nil.
func (m Manifest) clone() Manifest {
	c := m

	c.Roster = append([]Seat{}, m.Roster...)
	c.Rules.Text = append([]RuleText{}, m.Rules.Text...)
	c.Rules.GroupsOff = append([]string{}, m.Rules.GroupsOff...)
	c.Approvals = make([]Approval, len(m.Approvals))

	for i, a := range m.Approvals {
		a.Who.Seats = append([]string(nil), a.Who.Seats...)
		c.Approvals[i] = a
	}

	return c
}

// next is a copy of m that is one change on: a version higher, changed
// now, and not signed any more.
func (m Manifest) next(now time.Time) Manifest {
	c := m.clone()
	c.Version++
	c.Changed = stamp(now)
	c.Sig = ""

	return c
}

// SeatByID is the seat with that id.
func (m Manifest) SeatByID(id string) (Seat, bool) {
	return SeatIn(m.Roster, id)
}

// SeatIn is the seat with that id in a roster.
func SeatIn(roster []Seat, id string) (Seat, bool) {
	for _, s := range roster {
		if s.Seat == id {
			return s, true
		}
	}

	return Seat{}, false
}

/*
 * Accept adds the seat that asked to join. Refused when the licence has no
 * free seat (SeatsFull): an office of five is five, and the sixth waits
 * until one leaves or a larger key is entered. Every seat checks the same
 * count again by itself (Believe), so an admin program that skipped this
 * would write a manifest nobody believes.
 *
 * shown is the key the admin was shown for this request, as its short
 * form (Fingerprint) or whole: what they compared by voice with the
 * person who asked. A request is a file anybody who reaches the folder
 * can write over, under the same seat and the same name, with a key of
 * their own, between the admin's look and their yes. So the yes names the
 * key, and a request that carries another one is refused (JoinSwapped):
 * the admin looks again.
 */
func (m Manifest) Accept(j Join, shown string, role Role, publishes bool, now time.Time) (Manifest, error) {
	if err := j.Verify(); err != nil {
		return m, err
	}

	if shown == "" || (shown != Fingerprint(j.Key) && shown != string(j.Key)) {
		return m, refuse(JoinSwapped, "the request to join of seat %s is not the one that was shown", j.Seat)
	}

	if !validRole(role) {
		return m, refuse(BadRole, "%q is not a role", role)
	}

	l, err := usable(m.Licence, now)
	if err != nil {
		return m, err
	}

	if len(m.Roster) >= l.Seats {
		return m, refuse(SeatsFull, "all %d seats of the licence are taken", l.Seats)
	}

	for _, s := range m.Roster {
		if s.Seat == j.Seat {
			return m, refuse(SeatTaken, "seat %s is already in the office", j.Seat)
		}

		if s.Key == j.Key {
			return m, refuse(KeyTaken, "a seat with that key is already in the office")
		}
	}

	if j.Key == m.AdminKey {
		return m, refuse(KeyTaken, "that is the office's own key")
	}

	c := m.next(now)
	c.Roster = append(c.Roster, Seat{
		Seat: j.Seat, Name: j.Name, Role: role, Key: j.Key,
		Publishes: publishes || role == Admin, Added: stamp(now),
	})

	return c, nil
}

/*
 * Remove takes a seat out, which frees its place. What that seat signed
 * stops being believed from the next manifest on: its library entries
 * leave every mirror and its decisions no longer count.
 *
 * The last admin cannot be removed: an office always has somebody who may
 * approve what its rules leave to the admin.
 */
func (m Manifest) Remove(seat string, now time.Time) (Manifest, error) {
	at := m.indexOf(seat)
	if at < 0 {
		return m, refuse(SeatUnknown, "no seat %s in the office", seat)
	}

	if m.Roster[at].Role == Admin && m.admins() == 1 {
		return m, refuse(LastAdmin, "the office would have no admin")
	}

	c := m.next(now)
	c.Roster = append(c.Roster[:at], c.Roster[at+1:]...)

	return c, nil
}

// SetRole changes what a seat is. An admin always publishes.
func (m Manifest) SetRole(seat string, role Role, now time.Time) (Manifest, error) {
	at := m.indexOf(seat)
	if at < 0 {
		return m, refuse(SeatUnknown, "no seat %s in the office", seat)
	}

	if !validRole(role) {
		return m, refuse(BadRole, "%q is not a role", role)
	}

	if m.Roster[at].Role == Admin && role != Admin && m.admins() == 1 {
		return m, refuse(LastAdmin, "the office would have no admin")
	}

	c := m.next(now)
	c.Roster[at].Role = role

	if role == Admin {
		c.Roster[at].Publishes = true
	}

	return c, nil
}

// SetPublishes changes whether a seat may add to the shared library. An
// admin always may.
func (m Manifest) SetPublishes(seat string, publishes bool, now time.Time) (Manifest, error) {
	at := m.indexOf(seat)
	if at < 0 {
		return m, refuse(SeatUnknown, "no seat %s in the office", seat)
	}

	c := m.next(now)
	c.Roster[at].Publishes = publishes || c.Roster[at].Role == Admin

	return c, nil
}

// Rename changes the office's name.
func (m Manifest) Rename(name string, now time.Time) (Manifest, error) {
	clean, err := CleanName(name)
	if err != nil {
		return m, err
	}

	c := m.next(now)
	c.Name = clean

	return c, nil
}

/*
 * SetLicence puts another licence key in: a renewal, or a key for more
 * seats. The key must read and work today, and must be for at least the
 * seats the office already has. Whether it was issued to the same company
 * cannot be known without asking anybody, so the page shows the company
 * the new key names.
 */
func (m Manifest) SetLicence(text string, now time.Time) (Manifest, error) {
	l, err := usable(text, now)
	if err != nil {
		return m, err
	}

	if len(m.Roster) > l.Seats {
		return m, refuse(SeatsFull, "the key is for %d seats and the office has %d", l.Seats, len(m.Roster))
	}

	c := m.next(now)
	c.Licence = licence.Clean(text)

	return c, nil
}

// SetRules replaces the office's rules.
func (m Manifest) SetRules(r Rules, now time.Time) (Manifest, error) {
	if err := checkRules(r); err != nil {
		return m, err
	}

	c := m.next(now)
	c.Rules = Rules{
		Text: append([]RuleText{}, r.Text...), GroupsOff: append([]string{}, r.GroupsOff...),
		PrivateOnly: r.PrivateOnly, Audit: r.Audit,
	}

	return c, nil
}

// SetApprovals replaces the approval rules.
func (m Manifest) SetApprovals(rules []Approval, now time.Time) (Manifest, error) {
	if err := checkApprovals(rules); err != nil {
		return m, err
	}

	c := m.next(now)
	c.Approvals = make([]Approval, len(rules))

	for i, a := range rules {
		a.Who.Seats = append([]string(nil), a.Who.Seats...)
		c.Approvals[i] = a
	}

	return c, nil
}

func (m Manifest) indexOf(seat string) int {
	for i, s := range m.Roster {
		if s.Seat == seat {
			return i
		}
	}

	return -1
}

func (m Manifest) admins() int {
	n := 0

	for _, s := range m.Roster {
		if s.Role == Admin {
			n++
		}
	}

	return n
}

var groupForm = func(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}

	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}

	return true
}

func checkRules(r Rules) error {
	if len(r.Text) > MaxRuleTexts || len(r.GroupsOff) > MaxGroupsOff {
		return refuse(BadRule, "more rules than an office has")
	}

	ids := map[string]bool{}

	for _, t := range r.Text {
		if !ValidID(t.ID) || ids[t.ID] {
			return refuse(BadRule, "a rule's id is missing or used twice")
		}

		ids[t.ID] = true

		if strings.TrimSpace(t.Text) == "" || !utf8.ValidString(t.Text) || !utf8.ValidString(t.TextEN) ||
			utf8.RuneCountInString(t.Text) > MaxRuleText || utf8.RuneCountInString(t.TextEN) > MaxRuleText {
			return refuse(BadRule, "a rule is one to %d characters", MaxRuleText)
		}
	}

	groups := map[string]bool{}

	for _, g := range r.GroupsOff {
		if !groupForm(g) || groups[g] {
			return refuse(BadRule, "a tool group is named wrongly or twice")
		}

		groups[g] = true
	}

	return nil
}

/*
 * One rule for one action. Two rules about sending, one leaving it to the
 * admin and one to somebody else, would have no answer to "who decides";
 * the page offers each action once.
 */
func checkApprovals(rules []Approval) error {
	if len(rules) > MaxApprovals {
		return refuse(BadApproval, "more approval rules than an office has")
	}

	ids, actions := map[string]bool{}, map[string]bool{}

	for _, a := range rules {
		if !ValidID(a.ID) || ids[a.ID] {
			return refuse(BadApproval, "an approval rule's id is missing or used twice")
		}

		if !ValidAction(a.Action) || actions[a.Action] {
			return refuse(BadApproval, "an approval rule names one of %v, each once", Actions())
		}

		ids[a.ID], actions[a.Action] = true, true

		if !plainText(a.Note) || utf8.RuneCountInString(a.Note) > MaxNote {
			return refuse(BadApproval, "a note is at most %d characters on one line", MaxNote)
		}

		switch {
		case a.Who.Role != "":
			if a.Who.Role != WhoAdmin && a.Who.Role != WhoApprovers || len(a.Who.Seats) != 0 {
				return refuse(BadApproval, "who may approve is the admin, the approvers or seats by name")
			}
		case len(a.Who.Seats) == 0:
			return refuse(BadApproval, "an approval rule names who may approve")
		default:
			named := map[string]bool{}

			for _, s := range a.Who.Seats {
				if !ValidID(s) || named[s] {
					return refuse(BadApproval, "a seat in an approval rule is named wrongly or twice")
				}

				named[s] = true
			}
		}
	}

	return nil
}

/*
 * Check is whether m is what a manifest is, whoever signed it: the form of
 * every id, name, role and key, an admin among the seats, and no id or key
 * twice. The licence and the signature are not looked at here (Believe).
 */
func Check(m Manifest) error {
	if m.V != 1 || !ValidID(m.OfficeID) || m.Version < 1 || !m.AdminKey.Valid() || m.Changed.IsZero() {
		return refuse(HeldShape, "not a manifest of version 1")
	}

	if _, err := CleanName(m.Name); err != nil || len(m.Roster) == 0 || len(m.Roster) > MaxRoster {
		return refuse(HeldShape, "an office has a name and seats")
	}

	ids, keys := map[string]bool{}, map[Key]bool{}

	for _, s := range m.Roster {
		if ids[s.Seat] || keys[s.Key] {
			return refuse(HeldDuplicate, "two seats have one id or one key")
		}

		ids[s.Seat], keys[s.Key] = true, true

		if _, err := CleanName(s.Name); err != nil || !ValidID(s.Seat) || !validRole(s.Role) || !s.Key.Valid() {
			return refuse(HeldShape, "seat %q is not a seat", s.Seat)
		}

		if s.Key == m.AdminKey {
			return refuse(HeldShape, "a seat uses the office's own key")
		}
	}

	if m.admins() == 0 {
		return refuse(HeldShape, "the office has no admin")
	}

	if checkRules(m.Rules) != nil || checkApprovals(m.Approvals) != nil {
		return refuse(HeldShape, "the rules are not rules")
	}

	return nil
}

/*
 * signedBytes is THE spelling of a manifest that is signed: the struct
 * above, in its field order, with the signature empty and no list left as
 * null. It is the only function that writes a manifest for signing, and
 * verifying goes through it too: a manifest is read strictly into the
 * struct and written out again here, so there is one spelling and no
 * question which bytes were signed.
 */
func signedBytes(m Manifest) ([]byte, error) {
	c := m.clone()
	c.Sig = ""

	for i := range c.Approvals {
		if c.Approvals[i].Who.Role == "" && c.Approvals[i].Who.Seats == nil {
			c.Approvals[i].Who.Seats = []string{}
		}
	}

	return json.Marshal(c)
}

// Seal signs m with the office's admin key. Refused when the key is not
// the one m names, or m is not a manifest (Check).
func Seal(m Manifest, admin ed25519.PrivateKey) (Manifest, error) {
	if KeyOf(admin) != m.AdminKey || m.AdminKey == "" {
		return m, refuse(HeldSignature, "that is not the office's admin key")
	}

	if err := Check(m); err != nil {
		return m, err
	}

	raw, err := signedBytes(m)
	if err != nil {
		return m, err
	}

	sig, err := Sign(admin, PurposeManifest, raw)
	if err != nil {
		return m, err
	}

	c := m.clone()
	c.Sig = sig

	return c, nil
}

// Signed reports whether m carries the signature of key.
func Signed(m Manifest, key Key) bool {
	raw, err := signedBytes(m)
	if err != nil {
		return false
	}

	return Fits(key, PurposeManifest, raw, m.Sig)
}

// Encode is a manifest as office.json holds it, and as a seat keeps its
// last believed one.
func Encode(m Manifest) ([]byte, error) {
	c := m.clone()

	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}

	return append(raw, '\n'), nil
}

// Decode reads what Encode wrote, strictly: one object, no field this
// version does not know, nothing after it.
func Decode(raw []byte) (Manifest, error) {
	var m Manifest

	if err := strict(raw, &m); err != nil {
		return Manifest{}, refuse(BadManifest, "office.json is not a manifest: %v", err)
	}

	return m, nil
}

// strict reads exactly one JSON value with no unknown field into v.
func strict(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(v); err != nil {
		return err
	}

	if _, err := dec.Token(); err != io.EOF {
		return errors.New("something follows the end")
	}

	return nil
}

// Belief is whether a seat believes a manifest, and what the licence in
// it means now.
type Belief struct {
	// OK is whether the manifest is believed: its rules apply, its roster
	// decides whose signatures count.
	OK bool `json:"ok"`

	// Why is the fixed reason the office is held when it is not believed.
	Why string `json:"why,omitempty"`

	// LicenceWhy is, with HeldLicence, the licence's own reason.
	LicenceWhy string `json:"licence_why,omitempty"`

	// Licence and Status are the licence inside and where in its life it
	// is, whenever the licence could be read.
	Licence licence.Licence `json:"licence"`
	Status  licence.Status  `json:"status"`
}

/*
 * Believe is whether the seat that pinned the admin key `pinned` and last
 * saw version lastVersion believes m at now. A pure function: the same
 * four things in, the same answer out.
 *
 * In this order. The signature first, under the PINNED key and not the one
 * the manifest names: anybody who can write to the folder can write a
 * whole new office with a key of their own, and it is the pin that makes
 * that a different office. Then the version: an old manifest, signed and
 * real, put back in the folder to bring back a removed seat or drop a
 * rule, is refused by everyone who saw a newer one. Then the form, the
 * licence, and the count of seats against it.
 *
 * When the answer is no the office is HELD: the caller does not fall back
 * to the last manifest it believed for anything new (see the README for
 * what stops and what keeps applying). now is a time that has been through
 * licence.Clock.
 */
func Believe(m Manifest, pinned Key, lastVersion int64, now time.Time) Belief {
	if !pinned.Valid() || m.AdminKey != pinned || !Signed(m, pinned) {
		return Belief{Why: HeldSignature}
	}

	if m.Version < lastVersion {
		return Belief{Why: HeldRolledBack}
	}

	if err := Check(m); err != nil {
		return Belief{Why: Why(err)}
	}

	l, err := licence.Read(m.Licence)
	if err != nil {
		return Belief{Why: HeldLicence, LicenceWhy: licence.Why(err)}
	}

	st := licence.Decide(l, now)
	b := Belief{Licence: l, Status: st}

	switch {
	case st.State == licence.NotYet:
		b.Why = HeldNotYet
	case !st.Works:
		b.Why = HeldEnded
	case len(m.Roster) > l.Seats:
		b.Why = HeldSeats
	default:
		b.OK = true
	}

	return b
}

/*
 * Join is a request to join: who asks, under which seat id and with which
 * seat key, signed by that key. The signature proves one thing, that
 * whoever wrote the file holds the private half of the key in it; who the
 * person is, the admin knows by the name and by having been told to
 * expect them.
 */
type Join struct {
	Seat  string    `json:"seat"`
	Name  string    `json:"name"`
	Key   Key       `json:"key"`
	Asked time.Time `json:"asked"`
	Sig   string    `json:"sig"`
}

func (j Join) signedBytes() ([]byte, error) {
	j.Sig = ""

	return json.Marshal(j)
}

// NewJoin is a request to join as a new seat, signed with the seat's key.
func NewJoin(name string, seatKey ed25519.PrivateKey, now time.Time) (Join, error) {
	clean, err := CleanName(name)
	if err != nil {
		return Join{}, err
	}

	id, err := NewID("s")
	if err != nil {
		return Join{}, err
	}

	j := Join{Seat: id, Name: clean, Key: KeyOf(seatKey), Asked: stamp(now)}

	raw, err := j.signedBytes()
	if err != nil {
		return Join{}, err
	}

	if j.Sig, err = Sign(seatKey, PurposeJoin, raw); err != nil {
		return Join{}, err
	}

	return j, nil
}

// Verify is whether j is a request signed by the key it names.
func (j Join) Verify() error {
	if _, err := CleanName(j.Name); err != nil || !ValidID(j.Seat) || !j.Key.Valid() || j.Asked.IsZero() {
		return refuse(BadJoin, "not a request to join")
	}

	raw, err := j.signedBytes()
	if err != nil || !Fits(j.Key, PurposeJoin, raw, j.Sig) {
		return refuse(BadJoin, "the request is not signed by the key it names")
	}

	return nil
}

// marshalLine is v as one line of JSON with a line break after it.
func marshalLine(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}

	return append(raw, '\n'), nil
}
