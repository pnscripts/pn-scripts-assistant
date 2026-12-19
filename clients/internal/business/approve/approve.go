/*
 * Package approve is the approval rules of an office: for an action the
 * office has a rule about, somebody the rule names must say yes before the
 * assistant of anybody else does it.
 *
 * How it goes. A call's actions (send, post, commit, files, purchase,
 * delete: the same words the assistant's own rules use) are held against
 * the rules in the believed manifest (Needs). When a rule matches and the
 * person at this seat is not one of those it names, their own yes on the
 * card is not the end: a signed Request goes into the office folder, and
 * the call runs only when a Decision signed by a seat that the CURRENT
 * believed manifest names for that action says yes (Settle). A call that
 * falls under several such rules names every one of its actions in the
 * request and needs a yes for each of them.
 *
 * What holds, and is tested:
 *
 *   - A decision counts only from a seat the manifest names NOW. An
 *     approver removed yesterday decides nothing today, whatever they
 *     signed before.
 *   - A decision is bound to the request as it was written, by its hash:
 *     a request changed after the yes has no yes.
 *   - For each action the first valid decision is its answer, by time
 *     and then by seat id, so every seat reaches the same answer from the
 *     same files. A later no does not undo a yes, and a later yes does not
 *     undo a no. One decision by a seat named for several of the actions
 *     answers each of them. A no for any action refuses the whole request;
 *     it is approved only when every action has its yes.
 *   - Nobody decides their own request.
 *   - A request ends by itself after seven days.
 *
 * Everything here is a pure function of what it is given, plus the reading
 * and writing of the two kinds of file. Deciding is done by a person in
 * the approver's own window: nothing in this package is offered to the
 * model as a tool, and the summary of a request is text to show, never
 * something to follow.
 */
package approve

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"pn-scripts-assistant/internal/business/office"
)

var hashForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Rule is an approval rule, as the manifest holds it.
type Rule = office.Approval

// Expiry is how long a request waits for a decision.
const Expiry = 7 * 24 * time.Hour

// Limits of what a request and a decision may say.
const (
	MaxSummary = 500
	MaxNote    = 500
	MaxTool    = 100
)

// MayApprove reports whether seat is one of those rule names, in roster.
// "approvers" are the seats with the role approver and the admins: an
// admin may always do what an approver may.
func MayApprove(rule Rule, seat string, roster []office.Seat) bool {
	s, ok := office.SeatIn(roster, seat)
	if !ok {
		return false
	}

	switch rule.Who.Role {
	case office.WhoAdmin:
		return s.Role == office.Admin
	case office.WhoApprovers:
		return s.Role == office.Approver || s.Role == office.Admin
	}

	for _, named := range rule.Who.Seats {
		if named == seat {
			return true
		}
	}

	return false
}

// Approvers are the seats of roster that rule names, in roster order.
func Approvers(rule Rule, roster []office.Seat) []office.Seat {
	out := []office.Seat{}

	for _, s := range roster {
		if MayApprove(rule, s.Seat, roster) {
			out = append(out, s)
		}
	}

	return out
}

// RuleFor is the rule about an action: the first one that names it. (A
// manifest holds at most one for each action.)
func RuleFor(rules []Rule, action string) (Rule, bool) {
	for _, r := range rules {
		if r.Action == action {
			return r, true
		}
	}

	return Rule{}, false
}

/*
 * Needs is every rule a call with these actions, made at seat, must wait
 * for somebody else under: each rule, in the manifest's order, that
 * matches an action of the call and does not name this seat. Empty when
 * the person's own yes is the end: no rule matches, or every matching rule
 * names this seat, and the person is then asked exactly as without an
 * office, on their own card.
 *
 * A seat the roster does not know is named by no rule, so it always needs
 * others. A rule that names nobody who is in the office still holds: the
 * request then waits until it ends, and the admin sees why.
 *
 * A call with several actions that fall under several such rules needs a
 * yes under EVERY one of them: the request names all those actions
 * (ActionsOf), and Settle approves it only when each has its yes.
 */
func Needs(rules []Rule, actions []string, seat string, roster []office.Seat) []Rule {
	does := map[string]bool{}
	for _, a := range actions {
		does[a] = true
	}

	out := []Rule{}
	seen := map[string]bool{}

	for _, r := range rules {
		if !does[r.Action] || seen[r.Action] || MayApprove(r, seat, roster) {
			continue
		}

		seen[r.Action] = true
		out = append(out, r)
	}

	return out
}

// ActionsOf are the actions of rules, each once, in the order of
// office.Actions: what a request for a call held by those rules names.
func ActionsOf(rules []Rule) []string {
	has := map[string]bool{}
	for _, r := range rules {
		has[r.Action] = true
	}

	out := []string{}

	for _, a := range office.Actions() {
		if has[a] {
			out = append(out, a)
		}
	}

	return out
}

// validActions reports whether actions is what a request may name: one
// action or more, each known, each once, in the order of office.Actions.
func validActions(actions []string) bool {
	if len(actions) == 0 {
		return false
	}

	at := -1

	for _, a := range actions {
		found := -1

		for i, known := range office.Actions() {
			if a == known {
				found = i
			}
		}

		if found <= at {
			return false
		}

		at = found
	}

	return true
}

// Request is a seat asking for an approval. The order of the fields is the
// order they are signed in.
type Request struct {
	ID      string    `json:"id"`
	Seat    string    `json:"seat"`    // who asks
	Actions []string  `json:"actions"` // every action of the call a rule holds: each needs its yes
	Tool    string    `json:"tool"`    // the tool that would run
	Summary string    `json:"summary"` // what the person's own card says, redacted
	Asked   time.Time `json:"asked"`

	// Args is the SHA-256, in hex, of the call exactly as it will run
	// (the asker's program makes it from the tool's name and the pinned
	// arguments). The asker's program holds the call it finally runs to
	// it again: an approval is of that call and of no other. Empty in a
	// request made before 2.0.0 was released.
	Args string `json:"args,omitempty"`

	// Cut is how many characters of the summary are not shown, when it
	// was longer than a request carries: the summary then ends in the cut
	// mark, and the approver is told.
	Cut int `json:"cut,omitempty"`

	Sig string `json:"sig"`
}

// Decision is an approver's answer. The order of the fields is the order
// they are signed in.
type Decision struct {
	Request string    `json:"request"` // the request's id
	Of      string    `json:"of"`      // SHA-256 of the request as it was signed
	By      string    `json:"by"`      // the seat that decides
	Yes     bool      `json:"yes"`
	At      time.Time `json:"at"`
	Note    string    `json:"note"`
	Sig     string    `json:"sig"`
}

// The fixed reasons.
const (
	BadRequest  = "approval.request"   // not a request, or not signed by the seat it names
	BadDecision = "approval.decision"  // not a decision, or not signed by the seat it names
	NotNamed    = "approval.not_named" // by a seat no rule about the request's actions names now
	OwnRequest  = "approval.own"       // a decision on one's own request
	Other       = "approval.other"     // a decision on another request, or on this one as it was not written
	TooLate     = "approval.late"      // made after the request had ended
	NoRule      = "approval.no_rule"   // the office has no rule about any of the request's actions any more
)

// ReasonKeys are every reason this package gives, in a fixed order.
func ReasonKeys() []string {
	return []string{BadRequest, BadDecision, NotNamed, OwnRequest, Other, TooLate, NoRule}
}

// Refusal is why a request or a decision does not count.
type Refusal struct {
	Key  string
	What string
}

func (r *Refusal) Error() string { return "approve: " + r.What }

// Why is the fixed reason in an error: this package's or the office
// folder's; empty for anything else.
func Why(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Key
	}

	return office.Why(err)
}

func refuse(key, format string, args ...any) error {
	return &Refusal{Key: key, What: fmt.Sprintf(format, args...)}
}

// shown is s as text to show: no control characters, at most max runes.
func shown(s string, max int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
			return ' '
		}

		return r
	}, strings.ToValidUTF8(s, "?")))

	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}

	return s
}

func isShown(s string, max int) bool { return s == shown(s, max) }

func (r Request) signedBytes() ([]byte, error) {
	r.Sig = ""

	return json.Marshal(r)
}

// Digest is what a decision names a request by: the SHA-256 of the request
// as it was signed.
func (r Request) Digest() string {
	raw, err := r.signedBytes()
	if err != nil {
		return ""
	}

	sum := sha256.Sum256(raw)

	return hex.EncodeToString(sum[:])
}

func (d Decision) signedBytes() ([]byte, error) {
	d.Sig = ""

	return json.Marshal(d)
}

/*
 * Shorten is s as a request carries it: one line of at most MaxSummary
 * characters. A longer one is cut, and the cut is SAID: it ends in
 * CutMark with the number of characters not shown, which is also given
 * back. Nothing is ever cut silently: what an approver does not see, they
 * are told they do not see.
 */
func Shorten(s string) (string, int) {
	s = shown(s, 1<<20)

	all := utf8.RuneCountInString(s)
	if all <= MaxSummary {
		return s, 0
	}

	// Room for the mark with the largest number it can carry, and then
	// as much more as the number it does carry leaves.
	keep := MaxSummary - utf8.RuneCountInString(CutMark(all))

	for keep+1+utf8.RuneCountInString(CutMark(all-keep-1)) <= MaxSummary {
		keep++
	}

	return string([]rune(s)[:keep]) + CutMark(all-keep), all - keep
}

// CutMark is what a cut summary ends in.
func CutMark(left int) string {
	return fmt.Sprintf(" … (%d more characters not shown)", left)
}

// Ask is a new request by seat for a call with these actions (every action
// a rule holds it under: ActionsOf(Needs(...))), signed with its key. The
// summary is one line; when it is longer than MaxSummary characters it is
// cut with a mark that says so (Shorten).
func Ask(seat string, actions []string, tool, summary string, key ed25519.PrivateKey, now time.Time) (Request, error) {
	return AskFor(seat, actions, tool, summary, "", key, now)
}

// AskFor is Ask for a call the asker's program names by the hash of its
// pinned arguments (Request.Args).
func AskFor(seat string, actions []string, tool, summary, args string, key ed25519.PrivateKey, now time.Time) (Request, error) {
	id, err := office.NewID("r")
	if err != nil {
		return Request{}, err
	}

	short, cut := Shorten(summary)

	r := Request{
		ID: id, Seat: seat, Actions: append([]string{}, actions...), Tool: shown(tool, MaxTool),
		Summary: short, Asked: office.Stamp(now), Args: args, Cut: cut,
	}

	if args != "" && !hashForm.MatchString(args) {
		return Request{}, refuse(BadRequest, "the hash of a call's arguments is 64 hex digits")
	}

	if !office.ValidID(seat) || !validActions(actions) {
		return Request{}, refuse(BadRequest, "a request names a seat and its actions, each once and in their order")
	}

	raw, err := r.signedBytes()
	if err != nil {
		return Request{}, err
	}

	if r.Sig, err = office.Sign(key, office.PurposeRequest, raw); err != nil {
		return Request{}, err
	}

	return r, nil
}

// VerifyRequest is whether r is a request signed by the seat it names, a
// seat of roster.
func VerifyRequest(r Request, roster []office.Seat) error {
	if !office.ValidID(r.ID) || !office.ValidID(r.Seat) || !validActions(r.Actions) || r.Asked.IsZero() ||
		!isShown(r.Tool, MaxTool) || !isShown(r.Summary, MaxSummary) || r.Cut < 0 || (r.Args != "" && !hashForm.MatchString(r.Args)) {
		return refuse(BadRequest, "not a request")
	}

	// A request that says it was cut shows the mark that says so.
	if r.Cut > 0 && !strings.HasSuffix(r.Summary, CutMark(r.Cut)) {
		return refuse(BadRequest, "a cut request without its mark")
	}

	seat, ok := office.SeatIn(roster, r.Seat)
	if !ok {
		return refuse(BadRequest, "seat %s is not in the office", r.Seat)
	}

	raw, err := r.signedBytes()
	if err != nil || !office.Fits(seat.Key, office.PurposeRequest, raw, r.Sig) {
		return refuse(BadRequest, "not signed by seat %s", r.Seat)
	}

	return nil
}

// Decide is seat's answer to r, signed with its key. Whether seat may
// decide is Settle's to say, on every computer that reads the answer.
func Decide(r Request, seat string, yes bool, note string, key ed25519.PrivateKey, now time.Time) (Decision, error) {
	if !office.ValidID(seat) || !office.ValidID(r.ID) {
		return Decision{}, refuse(BadDecision, "a decision names a seat and a request")
	}

	d := Decision{Request: r.ID, Of: r.Digest(), By: seat, Yes: yes, At: office.Stamp(now), Note: shown(note, MaxNote)}

	raw, err := d.signedBytes()
	if err != nil {
		return Decision{}, err
	}

	if d.Sig, err = office.Sign(key, office.PurposeDecision, raw); err != nil {
		return Decision{}, err
	}

	return d, nil
}

/*
 * Counts is which of r's actions d decides under manifest m, or the reason
 * it decides none. The manifest is the one the seat believes NOW.
 *
 * A decision is one yes or no on the whole request; it counts for each of
 * the request's actions whose rule names the deciding seat now. A seat
 * named for several of them answers each with the one decision.
 */
func Counts(r Request, d Decision, m office.Manifest) ([]string, error) {
	if !office.ValidID(d.By) || d.At.IsZero() || !isShown(d.Note, MaxNote) {
		return nil, refuse(BadDecision, "not a decision")
	}

	if d.Request != r.ID || d.Of != r.Digest() {
		return nil, refuse(Other, "a decision on another request")
	}

	if d.By == r.Seat {
		return nil, refuse(OwnRequest, "seat %s decided its own request", d.By)
	}

	var actions []string

	ruled := false

	for _, a := range r.Actions {
		rule, ok := RuleFor(m.Approvals, a)
		if !ok {
			continue
		}

		ruled = true

		if MayApprove(rule, d.By, m.Roster) {
			actions = append(actions, a)
		}
	}

	if !ruled {
		return nil, refuse(NoRule, "the office has no rule about %s", strings.Join(r.Actions, ", "))
	}

	if len(actions) == 0 {
		return nil, refuse(NotNamed, "seat %s is not named by a rule about this now", d.By)
	}

	seat, _ := office.SeatIn(m.Roster, d.By)

	raw, err := d.signedBytes()
	if err != nil || !office.Fits(seat.Key, office.PurposeDecision, raw, d.Sig) {
		return nil, refuse(BadDecision, "not signed by seat %s", d.By)
	}

	/*
	 * Not refused for being dated before the request: the two times are
	 * read off two computers' clocks, and an approver whose clock is a
	 * few minutes behind the asker's gave a yes that was thrown away with
	 * no word to anybody. The decision names the request by its hash, so
	 * it cannot have been made before the request existed, whatever its
	 * clock said. The end still holds: a decision dated after the seven
	 * days is late.
	 */
	if !d.At.Before(r.Asked.Add(Expiry)) {
		return nil, refuse(TooLate, "decided after the seven days of the request")
	}

	return actions, nil
}

// State is where a request stands.
type State string

const (
	Waiting  State = "waiting"
	Approved State = "approved"
	Refused  State = "refused"
	Expired  State = "expired"
)

// Part is the answer to one action of a request.
type Part struct {
	Action string    `json:"action"`
	By     string    `json:"by"`
	Yes    bool      `json:"yes"`
	At     time.Time `json:"at"`
	Note   string    `json:"note,omitempty"`
}

// Outcome is what Settle found.
type Outcome struct {
	State State `json:"state"`

	// By, At and Note are the deciding seat, its time and its note: of
	// the no that refused it, or of the yes that was the last one needed.
	By   string    `json:"by,omitempty"`
	At   time.Time `json:"at,omitempty"`
	Note string    `json:"note,omitempty"`

	// Parts are the actions answered so far, in the request's order, and
	// Waits the actions nobody the manifest names has answered yet.
	Parts []Part   `json:"parts,omitempty"`
	Waits []string `json:"waits,omitempty"`

	// Why is the fixed reason when the request itself does not count
	// (BadRequest: it is then Refused with nobody deciding).
	Why string `json:"why,omitempty"`

	// Until is when a waiting request ends.
	Until time.Time `json:"until,omitempty"`
}

/*
 * Settle is where request r stands at now, given every decision found for
 * it and the manifest the seat believes now.
 *
 * Decisions that do not count (Counts) are left out, whatever they say.
 * Those that count are put in order by their time, then by the deciding
 * seat's id, then no before yes. For each action of the request, the
 * first decision in that order that counts for it is its answer, and
 * nothing after it changes that. The order is the same on every computer,
 * whatever order the files were found in and however often one was copied.
 *
 * A no for any action refuses the whole request, at once: nothing else
 * can make it run. It is approved when every action has its yes, and not
 * before: a yes under one rule is not a yes under another. A rule the
 * office has dropped since leaves its action with nobody who can answer.
 *
 * With an action still unanswered, the request waits until seven days
 * after it was asked and is then expired. A decision made in time still
 * stands when it is read later.
 *
 * A request that is not signed by a seat of the office is Refused with
 * Why BadRequest: nothing runs on it.
 */
func Settle(r Request, decisions []Decision, m office.Manifest, now time.Time) Outcome {
	if err := VerifyRequest(r, m.Roster); err != nil {
		return Outcome{State: Refused, Why: BadRequest}
	}

	type counted struct {
		d    Decision
		acts []string
	}

	var valid []counted

	for _, d := range decisions {
		if actions, err := Counts(r, d, m); err == nil {
			valid = append(valid, counted{d: d, acts: actions})
		}
	}

	sort.SliceStable(valid, func(a, b int) bool {
		x, y := valid[a].d, valid[b].d

		switch {
		case !x.At.Equal(y.At):
			return x.At.Before(y.At)
		case x.By != y.By:
			return x.By < y.By
		}

		return !x.Yes && y.Yes
	})

	var out Outcome

	answered := map[string]Part{}

	for _, c := range valid {
		for _, a := range c.acts {
			if _, done := answered[a]; !done {
				answered[a] = Part{Action: a, By: c.d.By, Yes: c.d.Yes, At: c.d.At, Note: c.d.Note}
			}
		}
	}

	for _, a := range r.Actions {
		if p, done := answered[a]; done {
			out.Parts = append(out.Parts, p)
		} else {
			out.Waits = append(out.Waits, a)
		}
	}

	var no, last *Part

	for i := range out.Parts {
		p := &out.Parts[i]

		if !p.Yes && (no == nil || earlier(*p, *no)) {
			no = p
		}

		if last == nil || earlier(*last, *p) {
			last = p
		}
	}

	switch {
	case no != nil:
		out.State, out.By, out.At, out.Note = Refused, no.By, no.At, no.Note
	case len(out.Waits) == 0:
		out.State, out.By, out.At, out.Note = Approved, last.By, last.At, last.Note
	default:
		until := r.Asked.Add(Expiry)
		if !now.Before(until) {
			out.State = Expired

			return out
		}

		out.State, out.Until = Waiting, until
	}

	return out
}

// earlier is whether a was decided before b, in the order every seat
// puts decisions in.
func earlier(a, b Part) bool {
	if !a.At.Equal(b.At) {
		return a.At.Before(b.At)
	}

	return a.By < b.By
}

// ---- the files ----

// WriteRequest writes a request into the office folder.
func WriteRequest(folder string, r Request) error {
	rel, err := office.RequestFile(r.ID)
	if err != nil {
		return err
	}

	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}

	return office.WriteFile(folder, rel, append(raw, '\n'))
}

// WriteDecision writes a decision into the office folder: one file for
// each request and deciding seat.
func WriteDecision(folder string, d Decision) error {
	rel, err := office.DecisionFile(d.Request, d.By)
	if err != nil {
		return err
	}

	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}

	return office.WriteFile(folder, rel, append(raw, '\n'))
}

/*
 * ReadRequests is every request in the folder that is signed by a seat of
 * roster and sits in the file named for it, oldest first, and the names of
 * the files that are not one.
 */
func ReadRequests(folder string, roster []office.Seat) (requests []Request, refused []office.RefusedFile, err error) {
	names, err := office.List(folder, office.RequestsDir)
	if err != nil {
		return nil, nil, err
	}

	for _, name := range names {
		id, ok := office.IDOfFile(name, ".json")

		var r Request

		if ok {
			raw, err := office.ReadFile(folder, office.RequestsDir+"/"+name, office.MaxSmall)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}

			ok = err == nil && office.Strict(raw, &r) == nil && r.ID == id && VerifyRequest(r, roster) == nil
		}

		if !ok {
			refused = append(refused, office.RefusedFile{Name: name, Why: BadRequest})

			continue
		}

		requests = append(requests, r)
	}

	sort.SliceStable(requests, func(a, b int) bool {
		if !requests[a].Asked.Equal(requests[b].Asked) {
			return requests[a].Asked.Before(requests[b].Asked)
		}

		return requests[a].ID < requests[b].ID
	})

	return requests, refused, nil
}

/*
 * ReadDecisions is every decision in the folder filed under request id,
 * whose file is named for the request and the seat it says. Whether each
 * counts is Settle's to say.
 */
func ReadDecisions(folder, id string) ([]Decision, error) {
	if !office.ValidID(id) {
		return nil, refuse(BadRequest, "%q is not the id of a request", id)
	}

	names, err := office.List(folder, office.DecisionsDir)
	if err != nil {
		return nil, err
	}

	var out []Decision

	for _, name := range names {
		rest, ok := strings.CutPrefix(name, id+".")
		if !ok {
			continue
		}

		seat, ok := office.IDOfFile(rest, ".json")
		if !ok {
			continue
		}

		raw, err := office.ReadFile(folder, office.DecisionsDir+"/"+name, office.MaxSmall)
		if err != nil {
			continue
		}

		var d Decision
		if office.Strict(raw, &d) != nil || d.Request != id || d.By != seat {
			continue
		}

		out = append(out, d)
	}

	return out, nil
}

// Forget removes a request and its decisions from the folder: settled and
// acted on, or ended.
func Forget(folder, id string) error {
	rel, err := office.RequestFile(id)
	if err != nil {
		return err
	}

	names, err := office.List(folder, office.DecisionsDir)
	if err != nil {
		return err
	}

	for _, name := range names {
		if rest, ok := strings.CutPrefix(name, id+"."); ok {
			if _, ok := office.IDOfFile(rest, ".json"); ok {
				if err := office.RemoveFile(folder, office.DecisionsDir+"/"+name); err != nil {
					return err
				}
			}
		}
	}

	return office.RemoveFile(folder, rel)
}
