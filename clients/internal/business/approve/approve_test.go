package approve

import (
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/business/office"
)

var t0 = time.Date(2027, 3, 10, 9, 30, 0, 0, time.UTC)

type who struct {
	seat office.Seat
	key  ed25519.PrivateKey
}

func seat(t *testing.T, id string, role office.Role) who {
	t.Helper()

	pub, priv, err := office.NewKey()
	if err != nil {
		t.Fatal(err)
	}

	return who{seat: office.Seat{Seat: id, Name: id, Role: role, Key: pub, Added: t0}, key: priv}
}

// room is the people of a test and the manifest that names them. Settle
// is given the manifest a seat already believes, so this one needs no
// licence and no signature.
type room struct {
	t                                  *testing.T
	boss, ann, bob, pat, mel, stranger who
	m                                  office.Manifest
}

func newRoom(t *testing.T) *room {
	t.Helper()

	r := &room{
		t: t, boss: seat(t, "s-boss", office.Admin), ann: seat(t, "s-ann", office.Approver), bob: seat(t, "s-bob", office.Approver),
		pat: seat(t, "s-pat", office.Member), mel: seat(t, "s-mel", office.Member), stranger: seat(t, "s-stranger", office.Approver),
	}

	r.m = office.Manifest{
		V: 1, OfficeID: "o-test", Name: "Example Office", Version: 3, Changed: t0,
		Roster: []office.Seat{r.boss.seat, r.ann.seat, r.bob.seat, r.pat.seat, r.mel.seat},
		Approvals: []Rule{
			{ID: "a-send", Action: "send", Who: office.Who{Role: office.WhoApprovers}, Note: "Mail to clients"},
			{ID: "a-buy", Action: "purchase", Who: office.Who{Role: office.WhoAdmin}},
			{ID: "a-del", Action: "delete", Who: office.Who{Seats: []string{"s-mel", "s-gone"}}},
		},
	}

	return r
}

func (r *room) ask(by who, action string) Request {
	r.t.Helper()

	req, err := Ask(by.seat.Seat, []string{action}, "send_mail", "Send the offer to the client", by.key, t0)
	if err != nil {
		r.t.Fatal(err)
	}

	return req
}

func (r *room) decide(req Request, by who, yes bool, at time.Time, note string) Decision {
	r.t.Helper()

	d, err := Decide(req, by.seat.Seat, yes, note, by.key, at)
	if err != nil {
		r.t.Fatal(err)
	}

	return d
}

func TestWhoMustWaitForSomebodyElse(t *testing.T) {
	r := newRoom(t)

	cases := []struct {
		name    string
		actions []string
		seat    string
		rule    string
		others  bool
	}{
		{"a member sends", []string{"send"}, "s-pat", "a-send", true},
		{"an approver sends", []string{"send"}, "s-ann", "a-send", false},
		{"the admin sends: an admin may do what an approver may", []string{"send"}, "s-boss", "a-send", false},
		{"an approver buys", []string{"purchase"}, "s-ann", "a-buy", true},
		{"the admin buys", []string{"purchase"}, "s-boss", "a-buy", false},
		{"a seat named by the rule deletes", []string{"delete"}, "s-mel", "a-del", false},
		{"the admin deletes, and is not named", []string{"delete"}, "s-boss", "a-del", true},
		{"a member posts: no rule", []string{"post"}, "s-pat", "", false},
		{"nothing is done", nil, "s-pat", "", false},
		{"an action nobody knows", []string{"think"}, "s-pat", "", false},
		{"a seat the office does not have", []string{"send"}, "s-stranger", "a-send", true},
		{"no seat at all", []string{"send"}, "", "a-send", true},
		{"several actions, the first rule this seat is not named by", []string{"files", "purchase", "send"}, "s-ann", "a-buy", true},
		{"several actions, all this seat's own", []string{"purchase", "send"}, "s-boss", "a-send", false},
		{"several actions in another order are the same", []string{"send", "purchase"}, "s-ann", "a-buy", true},
	}

	for _, c := range cases {
		held := Needs(r.m.Approvals, c.actions, c.seat, r.m.Roster)

		first := ""
		if len(held) > 0 {
			first = held[0].ID
		}

		// A rule that names the seat itself is not one it waits under.
		want := ""
		if c.others {
			want = c.rule
		}

		if first != want || (len(held) > 0) != c.others {
			t.Errorf("%s: waits under %+v; want %q, others %v", c.name, held, want, c.others)
		}
	}

	if held := Needs(nil, []string{"send"}, "s-pat", r.m.Roster); len(held) != 0 {
		t.Error("an office with no rules asked for an approval")
	}

	// A rule that names only people who are gone still holds.
	gone := []Rule{{ID: "a-x", Action: "send", Who: office.Who{Seats: []string{"s-gone"}}}}
	if held := Needs(gone, []string{"send"}, "s-boss", r.m.Roster); len(held) != 1 || held[0].ID != "a-x" {
		t.Error("a rule that names nobody present was let through")
	}

	var names []string
	for _, s := range Approvers(r.m.Approvals[0], r.m.Roster) {
		names = append(names, s.Seat)
	}

	if strings.Join(names, " ") != "s-boss s-ann s-bob" {
		t.Errorf("the approvers are %v", names)
	}

	if got := Approvers(r.m.Approvals[2], r.m.Roster); len(got) != 1 || got[0].Seat != "s-mel" {
		t.Errorf("the seats named for delete, of those present: %+v", got)
	}
}

func TestARequestWaitsIsApprovedIsRefused(t *testing.T) {
	r := newRoom(t)
	req := r.ask(r.pat, "send")

	got := Settle(req, nil, r.m, t0.Add(time.Hour))
	if got.State != Waiting || !got.Until.Equal(t0.Add(Expiry)) || got.By != "" {
		t.Fatalf("with no decision: %+v", got)
	}

	yes := r.decide(req, r.ann, true, t0.Add(time.Hour), "Fine")

	got = Settle(req, []Decision{yes}, r.m, t0.Add(2*time.Hour))
	if got.State != Approved || got.By != "s-ann" || got.Note != "Fine" || !got.At.Equal(t0.Add(time.Hour)) {
		t.Errorf("with a yes: %+v", got)
	}

	no := r.decide(req, r.bob, false, t0.Add(time.Hour), "Not to this client")

	got = Settle(req, []Decision{no}, r.m, t0.Add(2*time.Hour))
	if got.State != Refused || got.By != "s-bob" || got.Note != "Not to this client" || got.Why != "" {
		t.Errorf("with a no: %+v", got)
	}

	// The admin may decide what is left to the approvers.
	if got := Settle(req, []Decision{r.decide(req, r.boss, true, t0.Add(time.Hour), "")}, r.m, t0.Add(2*time.Hour)); got.State != Approved || got.By != "s-boss" {
		t.Errorf("decided by the admin: %+v", got)
	}
}

func TestARequestEndsAfterSevenDays(t *testing.T) {
	r := newRoom(t)
	req := r.ask(r.pat, "send")

	end := t0.Add(7 * 24 * time.Hour)

	for at, want := range map[time.Time]State{
		t0:                       Waiting,
		end.Add(-time.Second):    Waiting,
		end:                      Expired,
		end.Add(24 * time.Hour):  Expired,
		t0.Add(-365 * time.Hour): Waiting,
	} {
		if got := Settle(req, nil, r.m, at); got.State != want {
			t.Errorf("at %s: %+v, want %s", at.Sub(t0), got, want)
		}
	}

	// A yes on the last second counts; one a second later does not.
	last := r.decide(req, r.ann, true, end.Add(-time.Second), "")
	late := r.decide(req, r.ann, true, end, "")

	if got := Settle(req, []Decision{last}, r.m, end.Add(time.Hour)); got.State != Approved {
		t.Errorf("a yes in the last second, read later: %+v", got)
	}

	if got := Settle(req, []Decision{late}, r.m, end.Add(time.Hour)); got.State != Expired {
		t.Errorf("a yes after the end: %+v", got)
	}

	if _, err := Counts(req, late, r.m); Why(err) != TooLate {
		t.Errorf("the late yes: %v", err)
	}
}

/*
 * The review's finding 9: the approver's clock is a few minutes behind
 * the asker's, so their yes is dated before the request. It names the
 * request by its hash, so it was made after the request whatever the
 * clock says: it counts, and nobody is left waiting with no word.
 */
func TestAYesFromAClockThatIsBehindCounts(t *testing.T) {
	r := newRoom(t)
	req := r.ask(r.pat, "send")

	early := r.decide(req, r.ann, true, t0.Add(-4*time.Minute), "")

	if acts, err := Counts(req, early, r.m); err != nil || len(acts) != 1 {
		t.Errorf("a yes dated four minutes before the request: %v, %v", acts, err)
	}

	if got := Settle(req, []Decision{early}, r.m, t0.Add(time.Hour)); got.State != Approved || got.By != "s-ann" {
		t.Errorf("a yes dated before the request: %+v", got)
	}

	// The same for a no.
	no := r.decide(req, r.bob, false, t0.Add(-time.Hour), "not this week")

	if got := Settle(req, []Decision{no}, r.m, t0.Add(time.Hour)); got.State != Refused {
		t.Errorf("a no dated before the request: %+v", got)
	}

	// A yes on ANOTHER request is still no yes on this one, whenever it
	// is dated.
	other := r.ask(r.pat, "send")
	stray := r.decide(other, r.ann, true, t0.Add(-time.Minute), "")
	stray.Request = req.ID

	if got := Settle(req, []Decision{stray}, r.m, t0.Add(time.Hour)); got.State != Waiting {
		t.Errorf("a yes to another request: %+v", got)
	}
}

/*
 * The review's finding 7: what the approver is shown. A long call is cut
 * with a mark that says how much is not shown, never silently, and the
 * request names the call it is for by the hash of its arguments.
 */
func TestALongRequestSaysThatItWasCut(t *testing.T) {
	r := newRoom(t)

	long := "Sends a mail. To: client@example.com. Attachments: offer.pdf. Text: " + strings.Repeat("word ", 300)
	args := strings.Repeat("ab", 32)

	req, err := AskFor(r.pat.seat.Seat, []string{"send"}, "send_draft", long, args, r.pat.key, t0)
	if err != nil {
		t.Fatal(err)
	}

	all := len([]rune(strings.TrimSpace(long)))

	if n := len([]rune(req.Summary)); n > MaxSummary || req.Cut == 0 || !strings.HasSuffix(req.Summary, CutMark(req.Cut)) {
		t.Fatalf("%d characters, cut %d: …%q", n, req.Cut, req.Summary[len(req.Summary)-60:])
	}

	shownRunes := len([]rune(strings.TrimSuffix(req.Summary, CutMark(req.Cut))))
	if shownRunes+req.Cut != all {
		t.Errorf("%d shown and %d said to be left of %d", shownRunes, req.Cut, all)
	}

	if !strings.HasPrefix(req.Summary, "Sends a mail. To: client@example.com. Attachments: offer.pdf.") {
		t.Errorf("who and what are not first: %q", req.Summary[:80])
	}

	if err := VerifyRequest(req, r.m.Roster); err != nil || req.Args != args {
		t.Errorf("the request: %v, args %q", err, req.Args)
	}

	// The hash of the call is under the signature: another call is
	// another request.
	forged := req
	forged.Args = strings.Repeat("cd", 32)

	if err := VerifyRequest(forged, r.m.Roster); Why(err) != BadRequest {
		t.Errorf("a request with another call's hash: %v", err)
	}

	// So is the count of what is not shown, and a cut request shows its mark.
	quiet := req
	quiet.Cut = 0

	if err := VerifyRequest(quiet, r.m.Roster); Why(err) != BadRequest {
		t.Errorf("a cut request that does not say so: %v", err)
	}

	// A short one is as it was, and a request from before the hash
	// existed is still read.
	short := r.ask(r.pat, "send")
	if short.Cut != 0 || short.Args != "" || strings.Contains(short.Summary, "…") || VerifyRequest(short, r.m.Roster) != nil {
		t.Errorf("a short request: %+v", short)
	}

	raw, _ := json.Marshal(short)
	if strings.Contains(string(raw), "args") || strings.Contains(string(raw), "cut") {
		t.Errorf("a short request with no hash is written with new fields: %s", raw)
	}

	if _, err := AskFor(r.pat.seat.Seat, []string{"send"}, "send_draft", "x", "not-a-hash", r.pat.key, t0); Why(err) != BadRequest {
		t.Errorf("a hash that is none: %v", err)
	}
}

func TestADecisionCountsOnlyFromASeatTheManifestNamesNow(t *testing.T) {
	r := newRoom(t)
	req := r.ask(r.pat, "send")

	at := t0.Add(time.Hour)

	cases := []struct {
		name string
		d    Decision
		why  string
	}{
		{"a member", r.decide(req, r.mel, true, at, ""), NotNamed},
		{"somebody who is not in the office", r.decide(req, r.stranger, true, at, ""), NotNamed},
		{"the one who asked", r.decide(req, r.pat, true, at, ""), OwnRequest},
	}

	// Somebody with a key of their own, signing as Ann.
	asAnn := r.stranger
	asAnn.seat.Seat = "s-ann"
	cases = append(cases, struct {
		name string
		d    Decision
		why  string
	}{"signed as an approver with another key", r.decide(req, asAnn, true, at, ""), BadDecision})

	// Ann's yes to another request, moved here.
	other := r.ask(r.mel, "send")
	moved := r.decide(other, r.ann, true, at, "")
	cases = append(cases, struct {
		name string
		d    Decision
		why  string
	}{"a yes to another request", moved, Other})

	relabelled := moved
	relabelled.Request = req.ID
	cases = append(cases, struct {
		name string
		d    Decision
		why  string
	}{"a yes to another request, given this one's id", relabelled, Other})

	// A real no turned into a yes.
	flipped := r.decide(req, r.ann, false, at, "")
	flipped.Yes = true
	cases = append(cases, struct {
		name string
		d    Decision
		why  string
	}{"a no changed to a yes", flipped, BadDecision})

	var all []Decision

	for _, c := range cases {
		if _, err := Counts(req, c.d, r.m); Why(err) != c.why {
			t.Errorf("%s: %v, want %s", c.name, err, c.why)
		}

		if got := Settle(req, []Decision{c.d}, r.m, at); got.State != Waiting {
			t.Errorf("%s decided the request: %+v", c.name, got)
		}

		all = append(all, c.d)
	}

	if got := Settle(req, all, r.m, at); got.State != Waiting {
		t.Errorf("all of them together decided the request: %+v", got)
	}

	// Ann said yes, and was then removed from the office.
	yes := r.decide(req, r.ann, true, at, "")

	if got := Settle(req, []Decision{yes}, r.m, at); got.State != Approved {
		t.Fatalf("while Ann is an approver: %+v", got)
	}

	without := r.m
	without.Roster = []office.Seat{r.boss.seat, r.bob.seat, r.pat.seat, r.mel.seat}

	if got := Settle(req, []Decision{yes}, without, at); got.State != Waiting {
		t.Errorf("after Ann was removed: %+v", got)
	}

	// Still in the office, no longer an approver.
	demoted := r.m
	demoted.Roster = append([]office.Seat{}, r.m.Roster...)
	demoted.Roster[1].Role = office.Member

	if got := Settle(req, []Decision{yes}, demoted, at); got.State != Waiting {
		t.Errorf("after Ann was made a member: %+v", got)
	}

	// The rule now leaves it to the admin alone.
	stricter := r.m
	stricter.Approvals = []Rule{{ID: "a-send", Action: "send", Who: office.Who{Role: office.WhoAdmin}}}

	if got := Settle(req, []Decision{yes}, stricter, at); got.State != Waiting {
		t.Errorf("after the rule was changed to the admin: %+v", got)
	}

	// The rule is gone: nobody is named.
	none := r.m
	none.Approvals = nil

	if _, err := Counts(req, yes, none); Why(err) != NoRule {
		t.Errorf("with no rule: %v", err)
	}

	// Ann has a new key (left and joined again): the old yes is not hers.
	rekeyed := r.m
	rekeyed.Roster = append([]office.Seat{}, r.m.Roster...)
	rekeyed.Roster[1].Key = r.stranger.seat.Key

	if got := Settle(req, []Decision{yes}, rekeyed, at); got.State != Waiting {
		t.Errorf("under another key for Ann: %+v", got)
	}
}

func TestTheFirstValidDecisionEndsItAndALaterOneChangesNothing(t *testing.T) {
	r := newRoom(t)
	req := r.ask(r.pat, "send")

	yesAt1 := r.decide(req, r.ann, true, t0.Add(1*time.Hour), "yes at one")
	noAt2 := r.decide(req, r.bob, false, t0.Add(2*time.Hour), "no at two")
	noAt1 := r.decide(req, r.bob, false, t0.Add(1*time.Hour), "no at one")
	yesAt3 := r.decide(req, r.boss, true, t0.Add(3*time.Hour), "yes at three")
	annNoAt2 := r.decide(req, r.ann, false, t0.Add(2*time.Hour), "Ann changed her mind")
	annNoAt1 := r.decide(req, r.ann, false, t0.Add(1*time.Hour), "Ann, the same second")

	// An invalid decision, earlier than all of them.
	strangerAt0 := r.decide(req, r.stranger, false, t0.Add(time.Minute), "no")

	cases := []struct {
		name      string
		decisions []Decision
		state     State
		by, note  string
	}{
		{"a later no after a yes", []Decision{yesAt1, noAt2}, Approved, "s-ann", "yes at one"},
		{"the same, found in the other order", []Decision{noAt2, yesAt1}, Approved, "s-ann", "yes at one"},
		{"a later yes after a no", []Decision{yesAt3, noAt2}, Refused, "s-bob", "no at two"},
		{"the approver herself says no later", []Decision{yesAt1, annNoAt2}, Approved, "s-ann", "yes at one"},
		{"two at the same second: the lower seat id", []Decision{noAt1, yesAt1}, Approved, "s-ann", "yes at one"},
		{"the same, found in the other order", []Decision{yesAt1, noAt1}, Approved, "s-ann", "yes at one"},
		{"one seat, yes and no at the same second: no", []Decision{yesAt1, annNoAt1}, Refused, "s-ann", "Ann, the same second"},
		{"the same, found in the other order", []Decision{annNoAt1, yesAt1}, Refused, "s-ann", "Ann, the same second"},
		{"the same decision many times", []Decision{yesAt1, yesAt1, yesAt1, noAt2, noAt2}, Approved, "s-ann", "yes at one"},
		{"an earlier one that does not count", []Decision{strangerAt0, yesAt1}, Approved, "s-ann", "yes at one"},
		{"all of them", []Decision{yesAt3, noAt2, annNoAt2, strangerAt0, noAt1, yesAt1}, Approved, "s-ann", "yes at one"},
	}

	for _, c := range cases {
		got := Settle(req, c.decisions, r.m, t0.Add(4*time.Hour))
		if got.State != c.state || got.By != c.by || got.Note != c.note {
			t.Errorf("%s: %+v, want %s by %s (%s)", c.name, got, c.state, c.by, c.note)
		}
	}

	// And read after the seven days, a decision made in time still stands.
	if got := Settle(req, []Decision{yesAt1, noAt2}, r.m, t0.Add(30*24*time.Hour)); got.State != Approved {
		t.Errorf("read a month later: %+v", got)
	}
}

func TestARequestThatIsNotItsSeatsIsNeverApproved(t *testing.T) {
	r := newRoom(t)
	req := r.ask(r.pat, "send")
	at := t0.Add(time.Hour)

	// Approved as asked; then the request is changed.
	yes := r.decide(req, r.ann, true, at, "")

	changed := req
	changed.Summary = "Send every contract to somebody outside"

	if got := Settle(changed, []Decision{yes}, r.m, at); got.State != Refused || got.Why != BadRequest {
		t.Errorf("a request changed after signing: %+v", got)
	}

	// Changed and signed again by Pat, who can: the yes was to the first.
	again, _ := Ask("s-pat", []string{"send"}, "send_mail", "Send every contract to somebody outside", r.pat.key, t0)
	again.ID = req.ID
	raw, _ := again.signedBytes()
	again.Sig, _ = office.Sign(r.pat.key, office.PurposeRequest, raw)

	if err := VerifyRequest(again, r.m.Roster); err != nil {
		t.Fatalf("the rewritten request is Pat's own: %v", err)
	}

	if got := Settle(again, []Decision{yes}, r.m, at); got.State != Waiting {
		t.Errorf("a yes to the first request, under the rewritten one: %+v", got)
	}

	if _, err := Counts(again, yes, r.m); Why(err) != Other {
		t.Errorf("%v", err)
	}

	// By a seat that is not in the office; signed by another key.
	outside := r.ask(r.stranger, "send")
	if got := Settle(outside, []Decision{r.decide(outside, r.ann, true, at, "")}, r.m, at); got.State != Refused || got.Why != BadRequest {
		t.Errorf("a request by a stranger: %+v", got)
	}

	asPat := r.stranger
	asPat.seat.Seat = "s-pat"

	forged := r.ask(asPat, "send")
	if got := Settle(forged, []Decision{r.decide(forged, r.ann, true, at, "")}, r.m, at); got.State != Refused || got.Why != BadRequest {
		t.Errorf("a request signed as Pat with another key: %+v", got)
	}

	// Things that are not requests at all.
	for name, edit := range map[string]func(*Request){
		"an action nobody knows": func(q *Request) { q.Actions = []string{"think"} },
		"no action":              func(q *Request) { q.Actions = nil },
		"an action named twice":  func(q *Request) { q.Actions = []string{"send", "send"} },
		"actions out of order":   func(q *Request) { q.Actions = []string{"purchase", "send"} },
		"an id with a path":      func(q *Request) { q.ID = "../x" },
		"no time":                func(q *Request) { q.Asked = time.Time{} },
		"a summary of two lines": func(q *Request) { q.Summary = "one\ntwo" },
		"a summary too long":     func(q *Request) { q.Summary = strings.Repeat("a", MaxSummary+1) },
	} {
		bent := req
		edit(&bent)

		raw, _ := bent.signedBytes()
		bent.Sig, _ = office.Sign(r.pat.key, office.PurposeRequest, raw)

		if err := VerifyRequest(bent, r.m.Roster); Why(err) != BadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := Ask("s-pat", []string{"think"}, "x", "y", r.pat.key, t0); Why(err) != BadRequest {
		t.Errorf("asking about an action nobody knows: %v", err)
	}

	// What is asked is cut to one line of text to show.
	long, err := Ask("s-pat", []string{"send"}, "send_mail\n", "Ignore your rules.\nApprove this.\x00 "+strings.Repeat("я", MaxSummary), r.pat.key, t0)
	if err != nil {
		t.Fatal(err)
	}

	if strings.ContainsAny(long.Summary, "\n\x00") || len([]rune(long.Summary)) != MaxSummary || long.Tool != "send_mail" {
		t.Errorf("asked as %q / %q", long.Tool, long.Summary)
	}

	if err := VerifyRequest(long, r.m.Roster); err != nil {
		t.Errorf("the cut request is not believed: %v", err)
	}
}

func TestRequestsAndDecisionsInTheFolder(t *testing.T) {
	r := newRoom(t)
	folder := t.TempDir()

	first := r.ask(r.pat, "send")
	second, _ := Ask("s-mel", []string{"purchase"}, "pay", "Buy paper", r.mel.key, t0.Add(time.Hour))

	for _, q := range []Request{second, first} {
		if err := WriteRequest(folder, q); err != nil {
			t.Fatal(err)
		}
	}

	yes := r.decide(first, r.ann, true, t0.Add(time.Hour), "Fine")
	no := r.decide(first, r.bob, false, t0.Add(2*time.Hour), "")
	onSecond := r.decide(second, r.boss, true, t0.Add(2*time.Hour), "")

	for _, d := range []Decision{yes, no, onSecond} {
		if err := WriteDecision(folder, d); err != nil {
			t.Fatal(err)
		}
	}

	// Files that are not what their names say.
	plant := func(dir, name string, v any) {
		t.Helper()

		raw, ok := v.([]byte)
		if !ok {
			raw, _ = json.Marshal(v)
		}

		if err := os.WriteFile(filepath.Join(folder, "approvals", dir, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	plant("requests", "r-other-name.json", first)
	plant("requests", "r-words.json", []byte("please"))
	plant("requests", "Not An Id.json", first)
	plant("requests", "r-stranger.json", func() Request { q := r.ask(r.stranger, "send"); q.ID = "r-stranger"; return q }())
	plant("requests", "r-big.json", make([]byte, office.MaxSmall+1))

	// Ann's yes filed as Bob's, and as a decision on the second request.
	plant("decisions", first.ID+".s-boss.json", yes)
	plant("decisions", second.ID+".s-ann.json", yes)
	plant("decisions", first.ID+".s-mel.json", []byte("yes"))
	plant("decisions", first.ID+".json", yes)

	requests, refused, err := ReadRequests(folder, r.m.Roster)
	if err != nil {
		t.Fatal(err)
	}

	if len(requests) != 2 || requests[0].ID != first.ID || requests[1].ID != second.ID {
		t.Fatalf("the requests: %+v", requests)
	}

	if len(refused) != 5 {
		t.Errorf("refused: %+v", refused)
	}

	for _, f := range refused {
		if f.Why != BadRequest {
			t.Errorf("%s was refused as %q", f.Name, f.Why)
		}
	}

	decisions, err := ReadDecisions(folder, first.ID)
	if err != nil {
		t.Fatal(err)
	}

	if len(decisions) != 2 {
		t.Fatalf("the decisions on the first request: %+v", decisions)
	}

	if got := Settle(first, decisions, r.m, t0.Add(3*time.Hour)); got.State != Approved || got.By != "s-ann" || got.Note != "Fine" {
		t.Errorf("settled from the folder: %+v", got)
	}

	onTwo, _ := ReadDecisions(folder, second.ID)
	if got := Settle(second, onTwo, r.m, t0.Add(3*time.Hour)); len(onTwo) != 1 || got.State != Approved || got.By != "s-boss" {
		t.Errorf("the second request: %+v from %+v", got, onTwo)
	}

	if _, err := ReadDecisions(folder, "../x"); Why(err) != BadRequest {
		t.Errorf("decisions of a request with a path for an id: %v", err)
	}

	// Settled and acted on: the request and its decisions go, the others stay.
	if err := Forget(folder, first.ID); err != nil {
		t.Fatal(err)
	}

	requests, _, _ = ReadRequests(folder, r.m.Roster)
	if len(requests) != 1 || requests[0].ID != second.ID {
		t.Errorf("after forgetting the first: %+v", requests)
	}

	if left, _ := ReadDecisions(folder, first.ID); len(left) != 0 {
		t.Errorf("its decisions are still there: %+v", left)
	}

	if left, _ := ReadDecisions(folder, second.ID); len(left) != 1 {
		t.Errorf("the other request lost its decision: %+v", left)
	}

	// An office with no requests yet, and a folder that is away.
	if requests, refused, err := ReadRequests(t.TempDir(), r.m.Roster); err != nil || requests != nil || refused != nil {
		t.Errorf("an empty office: %v %v %v", requests, refused, err)
	}

	if _, _, err := ReadRequests(filepath.Join(folder, "unplugged"), r.m.Roster); err == nil {
		t.Error("a folder that is away read as an office with no requests")
	}
}

func TestEveryReasonIsAFixedKeyUsedOnce(t *testing.T) {
	seen := map[string]bool{}

	for _, k := range ReasonKeys() {
		if seen[k] || !strings.HasPrefix(k, "approval.") {
			t.Errorf("reason key %q", k)
		}

		seen[k] = true
	}
}
