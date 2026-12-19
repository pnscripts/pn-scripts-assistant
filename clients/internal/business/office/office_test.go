package office

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	_ "pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/business/licence"
)

var t0 = time.Date(2027, 3, 10, 9, 30, 0, 0, time.UTC)

// world is an office in a test: a signing key for licences made for the
// test, the admin's two keys and a sealed manifest.
type world struct {
	t        *testing.T
	issuer   ed25519.PrivateKey
	admin    ed25519.PrivateKey
	seat     ed25519.PrivateKey
	manifest Manifest
}

func licenceFor(t *testing.T, issuer ed25519.PrivateKey, seats int, from, until string) string {
	t.Helper()

	text, err := licence.Issue(licence.Licence{
		V: 1, ID: "B-2027-0001", Kid: "office-test", Company: "Example Office Ltd", Seats: seats,
		From: from, Until: until, Edition: licence.Edition, Issued: "2026-12-20",
	}, issuer)
	if err != nil {
		t.Fatal(err)
	}

	return text
}

func newWorld(t *testing.T, seats int) *world {
	t.Helper()

	pub, issuer, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(licence.TrustInATest("office-test", pub))

	adminKey, admin, _ := NewKey()
	seatKey, seat, _ := NewKey()

	m, err := Start("Example Office", licenceFor(t, issuer, seats, "2027-01-01", "2027-12-31"), "Alex", adminKey, seatKey, t0)
	if err != nil {
		t.Fatal(err)
	}

	w := &world{t: t, issuer: issuer, admin: admin, seat: seat}
	w.manifest = w.seal(m)

	return w
}

func (w *world) seal(m Manifest) Manifest {
	w.t.Helper()

	sealed, err := Seal(m, w.admin)
	if err != nil {
		w.t.Fatal(err)
	}

	return sealed
}

// join is a request to join by somebody new, and their key.
func join(t *testing.T, name string) (Join, ed25519.PrivateKey) {
	t.Helper()

	_, priv, _ := NewKey()

	j, err := NewJoin(name, priv, t0)
	if err != nil {
		t.Fatal(err)
	}

	return j, priv
}

// with adds n members to the office.
func (w *world) with(n int) {
	w.t.Helper()

	for i := 0; i < n; i++ {
		j, _ := join(w.t, "Member")

		m, err := w.manifest.Accept(j, Fingerprint(j.Key), Member, false, t0)
		if err != nil {
			w.t.Fatal(err)
		}

		w.manifest = w.seal(m)
	}
}

func believed(w *world, m Manifest) Belief {
	return Believe(m, w.manifest.AdminKey, w.manifest.Version, t0)
}

func TestANewOfficeIsBelievedByTheSeatThatPinnedItsKey(t *testing.T) {
	w := newWorld(t, 5)

	b := believed(w, w.manifest)
	if !b.OK || b.Why != "" || b.Licence.Seats != 5 || b.Status.State != licence.Active {
		t.Fatalf("belief %+v", b)
	}

	m := w.manifest
	if m.Version != 1 || len(m.Roster) != 1 || m.Roster[0].Role != Admin || !m.Roster[0].Publishes || !m.Rules.Audit {
		t.Errorf("a new office: %+v", m)
	}

	if m.Roster[0].Key == m.AdminKey {
		t.Error("the admin's seat signs with the office's own key")
	}
}

func TestAnOfficeIsNotStartedWithoutALicenceThatWorksToday(t *testing.T) {
	w := newWorld(t, 5)
	adminKey, _, _ := NewKey()
	seatKey, _, _ := NewKey()

	cases := map[string]string{
		"words":           "not a key",
		"an ended key":    licenceFor(t, w.issuer, 5, "2025-01-01", "2025-12-31"),
		"a key not begun": licenceFor(t, w.issuer, 5, "2028-01-01", "2028-12-31"),
	}

	wants := map[string]string{"words": licence.BadShape, "an ended key": licence.EndedKey, "a key not begun": licence.NotYetKey}

	for name, text := range cases {
		_, err := Start("Example Office", text, "Alex", adminKey, seatKey, t0)

		var r *Refusal
		if !errors.As(err, &r) || r.Key != BadLicence || r.Licence != wants[name] {
			t.Errorf("%s: %v", name, err)
		}
	}

	good := licenceFor(t, w.issuer, 5, "2027-01-01", "2027-12-31")

	if _, err := Start("  ", good, "Alex", adminKey, seatKey, t0); Why(err) != BadName {
		t.Errorf("an office with no name: %v", err)
	}

	if _, err := Start("Example Office", good, "Alex", adminKey, adminKey, t0); Why(err) != BadManifest {
		t.Errorf("one key for the office and the seat: %v", err)
	}
}

func TestAcceptingIsRefusedWhenEverySeatIsTaken(t *testing.T) {
	w := newWorld(t, 3)
	w.with(2)

	if len(w.manifest.Roster) != 3 || w.manifest.Version != 3 {
		t.Fatalf("roster %d, version %d", len(w.manifest.Roster), w.manifest.Version)
	}

	late, _ := join(t, "Late")

	after, err := w.manifest.Accept(late, Fingerprint(late.Key), Member, false, t0)
	if Why(err) != SeatsFull {
		t.Fatalf("a fourth seat on a licence for three: %v", err)
	}

	if len(after.Roster) != 3 || after.Version != w.manifest.Version || after.Sig != w.manifest.Sig {
		t.Error("the refused accept changed the manifest")
	}

	// Removing a seat frees its place.
	freed, err := w.manifest.Remove(w.manifest.Roster[2].Seat, t0)
	if err != nil {
		t.Fatal(err)
	}

	w.manifest = w.seal(freed)

	in, err := w.manifest.Accept(late, Fingerprint(late.Key), Approver, true, t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("after a seat left: %v", err)
	}

	got, ok := in.SeatByID(late.Seat)
	if !ok || got.Role != Approver || !got.Publishes || got.Name != "Late" || got.Key != late.Key || !got.Added.Equal(t0.Add(time.Hour)) {
		t.Errorf("the accepted seat: %+v", got)
	}

	if in.Sig != "" || in.Version != w.manifest.Version+1 {
		t.Errorf("a changed manifest is one version on and unsigned: version %d sig %q", in.Version, in.Sig)
	}

	if !believed(w, w.seal(in)).OK {
		t.Error("the office with the new seat is not believed")
	}

	// A larger key makes room too, a smaller one is refused.
	if _, err := w.manifest.SetLicence(licenceFor(t, w.issuer, 1, "2027-01-01", "2027-12-31"), t0); Why(err) != SeatsFull {
		t.Errorf("a key for one seat in an office of two: %v", err)
	}

	bigger, err := w.manifest.SetLicence(" "+licenceFor(t, w.issuer, 10, "2027-01-01", "2028-12-31")+"\n", t0)
	if err != nil {
		t.Fatal(err)
	}

	if b := believed(w, w.seal(bigger)); !b.OK || b.Licence.Seats != 10 {
		t.Errorf("with the larger key: %+v", b)
	}
}

func TestASeatIdOrASeatKeyIsInAnOfficeOnce(t *testing.T) {
	w := newWorld(t, 5)

	j, priv := join(t, "Sam")

	m, err := w.manifest.Accept(j, Fingerprint(j.Key), Member, false, t0)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := m.Accept(j, Fingerprint(j.Key), Member, false, t0); Why(err) != SeatTaken {
		t.Errorf("the same request twice: %v", err)
	}

	again, err := NewJoin("Sam again", priv, t0)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := m.Accept(again, Fingerprint(again.Key), Member, false, t0); Why(err) != KeyTaken {
		t.Errorf("a second seat with the same key: %v", err)
	}

	// A request that is not signed by its own key.
	forged, _ := join(t, "Forged")
	forged.Name = "Somebody Else"

	if _, err := m.Accept(forged, Fingerprint(forged.Key), Member, false, t0); Why(err) != BadJoin {
		t.Errorf("a changed request: %v", err)
	}

	other, _ := join(t, "Other")
	stolen := j
	stolen.Key = other.Key

	if _, err := m.Accept(stolen, Fingerprint(stolen.Key), Member, false, t0); Why(err) != BadJoin {
		t.Errorf("a request with another key put in: %v", err)
	}

	if _, err := m.Accept(other, Fingerprint(other.Key), "owner", false, t0); Why(err) != BadRole {
		t.Errorf("a role that is not one: %v", err)
	}
}

func TestRolesAndTheLastAdmin(t *testing.T) {
	w := newWorld(t, 5)
	w.with(1)

	admin, member := w.manifest.Roster[0].Seat, w.manifest.Roster[1].Seat

	if _, err := w.manifest.Remove(admin, t0); Why(err) != LastAdmin {
		t.Errorf("removing the only admin: %v", err)
	}

	if _, err := w.manifest.SetRole(admin, Member, t0); Why(err) != LastAdmin {
		t.Errorf("the only admin made a member: %v", err)
	}

	if _, err := w.manifest.SetRole("s-nobody", Member, t0); Why(err) != SeatUnknown {
		t.Errorf("a seat that is not there: %v", err)
	}

	if _, err := w.manifest.Remove("s-nobody", t0); Why(err) != SeatUnknown {
		t.Errorf("removing a seat that is not there: %v", err)
	}

	m, err := w.manifest.SetRole(member, Admin, t0)
	if err != nil {
		t.Fatal(err)
	}

	if s, _ := m.SeatByID(member); s.Role != Admin || !s.Publishes {
		t.Errorf("an admin always publishes: %+v", s)
	}

	if m, err = m.SetPublishes(member, false, t0); err != nil {
		t.Fatal(err)
	}

	if s, _ := m.SeatByID(member); !s.Publishes {
		t.Error("an admin was stopped from publishing")
	}

	// With two admins the first can step down.
	if m, err = m.SetRole(admin, Approver, t0); err != nil {
		t.Fatalf("with a second admin: %v", err)
	}

	if m, err = m.SetPublishes(admin, false, t0); err != nil {
		t.Fatal(err)
	}

	if s, _ := m.SeatByID(admin); s.Role != Approver || s.Publishes {
		t.Errorf("%+v", s)
	}

	if !believed(w, w.seal(m)).OK {
		t.Error("not believed after the roles changed")
	}

	if len(w.manifest.Roster) != 2 || w.manifest.Roster[1].Role != Member {
		t.Error("changing a copy changed the manifest it was made from")
	}
}

func TestAManifestReSignedByAnotherKeyIsNotBelieved(t *testing.T) {
	w := newWorld(t, 5)
	w.with(1)

	intruderKey, intruder, _ := NewKey()

	// The whole office taken over: the intruder's key named and used.
	taken := w.manifest.clone()
	taken.AdminKey = intruderKey
	taken.Version++

	taken, err := Seal(taken, intruder)
	if err != nil {
		t.Fatal(err)
	}

	if !Signed(taken, intruderKey) {
		t.Fatal("the intruder's manifest is not even signed by the intruder")
	}

	if b := believed(w, taken); b.OK || b.Why != HeldSignature {
		t.Errorf("an office re-signed by another key: %+v", b)
	}

	// The admin key still named, the signature the intruder's.
	raw, _ := signedBytes(w.manifest)
	sig, _ := Sign(intruder, PurposeManifest, raw)

	forged := w.manifest.clone()
	forged.Sig = sig

	if b := believed(w, forged); b.OK || b.Why != HeldSignature {
		t.Errorf("the intruder's signature under the admin's name: %+v", b)
	}

	// Each thing changed after signing.
	for name, edit := range map[string]func(*Manifest){
		"the name":       func(m *Manifest) { m.Name = "Another Office" },
		"a role":         func(m *Manifest) { m.Roster[1].Role = Admin },
		"publishes":      func(m *Manifest) { m.Roster[1].Publishes = true },
		"a seat's key":   func(m *Manifest) { m.Roster[1].Key = intruderKey },
		"the audit off":  func(m *Manifest) { m.Rules.Audit = false },
		"private off":    func(m *Manifest) { m.Rules.PrivateOnly = true },
		"a rule added":   func(m *Manifest) { m.Rules.Text = append(m.Rules.Text, RuleText{ID: "r1", Text: "Anything goes."}) },
		"the version":    func(m *Manifest) { m.Version += 10 },
		"the time":       func(m *Manifest) { m.Changed = m.Changed.Add(time.Second) },
		"no signature":   func(m *Manifest) { m.Sig = "" },
		"a seat removed": func(m *Manifest) { m.Roster = m.Roster[:1] },
	} {
		changed := w.manifest.clone()
		edit(&changed)

		if b := believed(w, changed); b.OK || b.Why != HeldSignature {
			t.Errorf("%s changed after signing: %+v", name, b)
		}
	}

	// A signature made for something else is not a signature on a manifest.
	asJoin, _ := Sign(w.admin, PurposeJoin, raw)
	wrongPurpose := w.manifest.clone()
	wrongPurpose.Sig = asJoin

	if believed(w, wrongPurpose).OK {
		t.Error("a signature made for a join was taken under a manifest")
	}

	// And a seat that pinned nothing believes nothing.
	if b := Believe(w.manifest, "", 0, t0); b.OK {
		t.Error("believed with no pinned key")
	}
}

func TestARolledBackManifestIsNotBelieved(t *testing.T) {
	w := newWorld(t, 5)
	old := w.manifest
	w.with(2)

	removed, err := w.manifest.Remove(w.manifest.Roster[2].Seat, t0)
	if err != nil {
		t.Fatal(err)
	}

	w.manifest = w.seal(removed) // version 4

	// The manifest that still had the removed seat, real and signed.
	if b := believed(w, old); b.OK || b.Why != HeldRolledBack {
		t.Errorf("version %d after version %d was seen: %+v", old.Version, w.manifest.Version, b)
	}

	if b := Believe(w.manifest, w.manifest.AdminKey, w.manifest.Version, t0); !b.OK {
		t.Errorf("the same version again: %+v", b)
	}

	if b := Believe(w.manifest, w.manifest.AdminKey, w.manifest.Version+1, t0); b.Why != HeldRolledBack {
		t.Errorf("one version behind: %+v", b)
	}

	// A seat that joins now has seen nothing and believes what it finds.
	if b := Believe(w.manifest, w.manifest.AdminKey, 0, t0); !b.OK {
		t.Errorf("a new seat: %+v", b)
	}
}

func TestARosterOneOverTheLicenceIsNotBelieved(t *testing.T) {
	w := newWorld(t, 3)
	w.with(2)

	if !believed(w, w.manifest).OK {
		t.Fatal("three seats on a licence for three are not believed")
	}

	// An admin program that skipped the count: a fourth seat written in
	// and signed with the real admin key.
	j, _ := join(t, "One Too Many")

	over := w.manifest.next(t0)
	over.Roster = append(over.Roster, Seat{Seat: j.Seat, Name: j.Name, Role: Member, Key: j.Key, Added: t0})
	over = w.seal(over)

	if b := believed(w, over); b.OK || b.Why != HeldSeats || b.Licence.Seats != 3 {
		t.Errorf("four seats on a licence for three: %+v", b)
	}
}

func TestTwoSeatsWithOneKeyOrOneIdAreNotBelieved(t *testing.T) {
	w := newWorld(t, 5)
	w.with(1)

	twin := w.manifest.Roster[1]

	sameKey := w.manifest.next(t0)
	sameKey.Roster = append(sameKey.Roster, Seat{Seat: "s-twin", Name: "Twin", Role: Member, Key: twin.Key, Added: t0})

	if _, err := Seal(sameKey, w.admin); Why(err) != HeldDuplicate {
		t.Fatalf("sealing two seats with one key: %v", err)
	}

	// Signed all the same, by a program that does not check.
	raw, _ := signedBytes(sameKey)
	sameKey.Sig, _ = Sign(w.admin, PurposeManifest, raw)

	if b := believed(w, sameKey); b.OK || b.Why != HeldDuplicate {
		t.Errorf("two seats with one key: %+v", b)
	}

	otherKey, _, _ := NewKey()

	sameID := w.manifest.next(t0)
	sameID.Roster = append(sameID.Roster, Seat{Seat: twin.Seat, Name: "Twin", Role: Admin, Key: otherKey, Added: t0})
	raw, _ = signedBytes(sameID)
	sameID.Sig, _ = Sign(w.admin, PurposeManifest, raw)

	if b := believed(w, sameID); b.OK || b.Why != HeldDuplicate {
		t.Errorf("two seats with one id: %+v", b)
	}
}

func TestASignedManifestThatIsNotOneIsHeld(t *testing.T) {
	w := newWorld(t, 5)
	w.with(1)

	sign := func(m Manifest) Manifest {
		raw, _ := signedBytes(m)
		m.Sig, _ = Sign(w.admin, PurposeManifest, raw)

		return m
	}

	for name, edit := range map[string]func(*Manifest){
		"another version of the form": func(m *Manifest) { m.V = 2 },
		"no seats":                    func(m *Manifest) { m.Roster = nil },
		"no admin":                    func(m *Manifest) { m.Roster[0].Role = Member },
		"a role nobody knows":         func(m *Manifest) { m.Roster[1].Role = "owner" },
		"a seat id with a path":       func(m *Manifest) { m.Roster[1].Seat = "../../x" },
		"a seat key that is not one":  func(m *Manifest) { m.Roster[1].Key = "abc" },
		"a seat with the office key":  func(m *Manifest) { m.Roster[1].Key = m.AdminKey },
		"an office id with a path":    func(m *Manifest) { m.OfficeID = "a/b" },
		"a name with a line break":    func(m *Manifest) { m.Name = "Example\nOffice" },
		"two rules for one action": func(m *Manifest) {
			m.Approvals = []Approval{{ID: "a1", Action: "send", Who: Who{Role: WhoAdmin}}, {ID: "a2", Action: "send", Who: Who{Role: WhoApprovers}}}
		},
		"a rule for no action":      func(m *Manifest) { m.Approvals = []Approval{{ID: "a1", Action: "think", Who: Who{Role: WhoAdmin}}} },
		"a rule for nobody":         func(m *Manifest) { m.Approvals = []Approval{{ID: "a1", Action: "send"}} },
		"a tool group with a space": func(m *Manifest) { m.Rules.GroupsOff = []string{"web tools"} },
		"an empty rule":             func(m *Manifest) { m.Rules.Text = []RuleText{{ID: "r1", Text: " "}} },
	} {
		bent := w.manifest.next(t0)
		edit(&bent)

		if b := believed(w, sign(bent)); b.OK || b.Why != HeldShape {
			t.Errorf("%s: %+v", name, b)
		}
	}
}

func TestTheLicenceInsideDecidesToTheDay(t *testing.T) {
	w := newWorld(t, 5) // 2027-01-01 to 2027-12-31

	at := func(y int, mo time.Month, d int) time.Time { return time.Date(y, mo, d, 12, 0, 0, 0, time.UTC) }

	cases := []struct {
		now   time.Time
		ok    bool
		why   string
		state licence.State
	}{
		{at(2026, 12, 1), false, HeldNotYet, licence.NotYet},
		{at(2027, 6, 1), true, "", licence.Active},
		{at(2027, 12, 20), true, "", licence.Ending},
		{at(2028, 1, 10), true, "", licence.Grace},
		{at(2028, 1, 15), false, HeldEnded, licence.Ended},
	}

	for _, c := range cases {
		b := Believe(w.manifest, w.manifest.AdminKey, 1, c.now)
		if b.OK != c.ok || b.Why != c.why || b.Status.State != c.state {
			t.Errorf("at %s: %+v", c.now.Format("2006-01-02"), b)
		}
	}

	// A licence that no longer reads: the signing key taken out of the
	// program.
	_, stranger, _ := ed25519.GenerateKey(rand.Reader)

	swapped := w.manifest.next(t0)
	swapped.Licence = licenceFor(t, stranger, 500, "2027-01-01", "2027-12-31")

	if b := believed(w, w.seal(swapped)); b.OK || b.Why != HeldLicence || b.LicenceWhy != licence.BadSignature {
		t.Errorf("a licence signed by a stranger: %+v", b)
	}
}

func TestRulesAndApprovalRulesAreSignedAndReadBackTheSame(t *testing.T) {
	w := newWorld(t, 5)
	w.with(2)

	m, err := w.manifest.SetRules(Rules{
		Text:        []RuleText{{ID: "r1", Text: "Никога не изпращай оферта без проверка <от> колега & подпис.", TextEN: "Never send an offer unchecked."}},
		GroupsOff:   []string{"browser", "money.pay"},
		PrivateOnly: true, Audit: true,
	}, t0)
	if err != nil {
		t.Fatal(err)
	}

	m, err = m.SetApprovals([]Approval{
		{ID: "a1", Action: "send", Who: Who{Role: WhoAdmin}, Note: "Mail to clients"},
		{ID: "a2", Action: "purchase", Who: Who{Role: WhoApprovers}},
		{ID: "a3", Action: "delete", Who: Who{Seats: []string{m.Roster[1].Seat, m.Roster[2].Seat}}},
	}, t0)
	if err != nil {
		t.Fatal(err)
	}

	sealed := w.seal(m)

	raw, err := Encode(sealed)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{`"who":"admin"`, `"who":"approvers"`, `"who":["` + m.Roster[1].Seat + `","` + m.Roster[2].Seat + `"]`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("office.json does not say %s", want)
		}
	}

	back, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}

	if b := believed(w, back); !b.OK {
		t.Fatalf("read back: %+v", b)
	}

	if back.Rules.Text[0].Text != sealed.Rules.Text[0].Text || len(back.Approvals) != 3 || back.Approvals[2].Who.Seats[1] != m.Roster[2].Seat {
		t.Errorf("read back as %+v", back)
	}

	// Refused changes leave the manifest as it was.
	for name, bad := range map[string][]Approval{
		"twice the action": {{ID: "a1", Action: "send", Who: Who{Role: WhoAdmin}}, {ID: "a2", Action: "send", Who: Who{Role: WhoAdmin}}},
		"twice the id":     {{ID: "a1", Action: "send", Who: Who{Role: WhoAdmin}}, {ID: "a1", Action: "post", Who: Who{Role: WhoAdmin}}},
		"nobody":           {{ID: "a1", Action: "send"}},
		"a role and seats": {{ID: "a1", Action: "send", Who: Who{Role: WhoAdmin, Seats: []string{"s1"}}}},
		"a seat twice":     {{ID: "a1", Action: "send", Who: Who{Seats: []string{"s1", "s1"}}}},
		"a made-up role":   {{ID: "a1", Action: "send", Who: Who{Role: "everyone"}}},
	} {
		if _, err := sealed.SetApprovals(bad, t0); Why(err) != BadApproval {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := sealed.SetRules(Rules{Text: []RuleText{{ID: "r1", Text: strings.Repeat("a", MaxRuleText+1)}}}, t0); Why(err) != BadRule {
		t.Errorf("a rule too long: %v", err)
	}

	// What the file may say about who approves, and nothing else.
	for _, bad := range []string{`"everyone"`, `7`, `null`, `{"role":"admin"}`, `[1,2]`} {
		var who Who
		if err := json.Unmarshal([]byte(bad), &who); err == nil {
			t.Errorf("who may approve was read from %s as %+v", bad, who)
		}
	}
}

func TestOnlyAManifestAndNothingMoreIsRead(t *testing.T) {
	w := newWorld(t, 5)
	raw, _ := Encode(w.manifest)
	text := strings.TrimSpace(string(raw))

	for name, bad := range map[string]string{
		"nothing":            "",
		"words":              "hello",
		"a list":             "[]",
		"an unknown field":   strings.Replace(text, `{"v":1,`, `{"v":1,"owner":"x",`, 1),
		"an unknown in seat": strings.Replace(text, `"role":"admin"`, `"role":"admin","super":true`, 1),
		"two manifests":      text + text,
		"cut short":          text[:len(text)/2],
		"a version as text":  strings.Replace(text, `"version":1`, `"version":"1"`, 1),
	} {
		if _, err := Decode([]byte(bad)); Why(err) != BadManifest {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := Decode(raw); err != nil {
		t.Fatal(err)
	}
}

func TestAFingerprintIsShortReadableAndTheKeys(t *testing.T) {
	a, _, _ := NewKey()
	b, _, _ := NewKey()

	form := regexp.MustCompile(`^[A-Z2-7]{4}-[A-Z2-7]{4}-[A-Z2-7]{4}-[A-Z2-7]{4}$`)

	fa, fb := Fingerprint(a), Fingerprint(b)
	if !form.MatchString(fa) || !form.MatchString(fb) {
		t.Fatalf("fingerprints %q %q", fa, fb)
	}

	if fa == fb || fa != Fingerprint(a) {
		t.Error("a fingerprint is one key's, every time")
	}

	// Fixed for all time: a seat that pinned a key last year compares the
	// same sixteen characters next year.
	if got := Fingerprint("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"); got != "MZUH-VLPY-MK6X-O3EP" {
		t.Errorf("the fingerprint of the key of 32 zero bytes is %q", got)
	}

	for _, bad := range []Key{"", "abc", Key(strings.Repeat("A", 44)), Key(strings.Repeat("!", 43))} {
		if Fingerprint(bad) != "" || bad.Valid() {
			t.Errorf("%q is a key", bad)
		}
	}
}

func TestAKeptKeyReadsBackAndSignsTheSame(t *testing.T) {
	pub, priv, _ := NewKey()

	back, err := PrivateFromText(PrivateText(priv))
	if err != nil || KeyOf(back) != pub {
		t.Fatalf("kept and read back: %v", err)
	}

	sig, _ := Sign(back, PurposeJoin, []byte("x"))
	if !Fits(pub, PurposeJoin, []byte("x"), sig) || Fits(pub, PurposeAudit, []byte("x"), sig) || Fits(pub, PurposeJoin, []byte("y"), sig) {
		t.Error("a signature fits what it was made for and nothing else")
	}

	if _, err := PrivateFromText("not a key"); err == nil {
		t.Error("words were read as a key")
	}
}

func TestIdsAndFileNames(t *testing.T) {
	for _, good := range []string{"s1", "sabcdefghijklmnop", "a-b-c", "0"} {
		if !ValidID(good) {
			t.Errorf("%q is not an id", good)
		}
	}

	for _, bad := range []string{"", "S1", "-a", "a b", "a/b", "..", "a.b", "nul", "com1", strings.Repeat("a", 41), "a\x00", "ю"} {
		if ValidID(bad) {
			t.Errorf("%q is an id", bad)
		}
	}

	id, err := NewID("s")
	if err != nil || !ValidID(id) || len(id) != 17 {
		t.Errorf("a new id %q: %v", id, err)
	}

	for _, good := range []string{"Offer 2027.pdf", "ценоразпис.docx", "SKILL.md", "a"} {
		if !ValidFileName(good) {
			t.Errorf("%q is not a file name", good)
		}
	}

	for _, bad := range []string{"", ".", "..", ".hidden", "a/b", `a\b`, "a:b", "nul.txt", "CON", "a.", "a ", " a", "a\nb", "a\x00b", strings.Repeat("a", 121), "what?.txt", "a\xffb"} {
		if ValidFileName(bad) {
			t.Errorf("%q is a file name", bad)
		}
	}

	for _, f := range []func() (string, error){
		func() (string, error) { return JoinFile("../../x") },
		func() (string, error) { return EntryFile("a/b") },
		func() (string, error) { return AuditFile("") },
		func() (string, error) { return RequestFile("..") },
		func() (string, error) { return DecisionFile("r1", "../s") },
		func() (string, error) { return DecisionFile("r.1", "s") },
		func() (string, error) { return LibraryFile("abc", "a.pdf") },
		func() (string, error) { return LibraryFile(strings.Repeat("a", 64), "../a.pdf") },
		func() (string, error) { return LibraryFile(strings.Repeat("A", 64), "a.pdf") },
	} {
		if rel, err := f(); Why(err) != FileName {
			t.Errorf("a name with path parts gave %q: %v", rel, err)
		}
	}

	if rel, _ := DecisionFile("r1", "s1"); rel != "approvals/decisions/r1.s1.json" {
		t.Errorf("a decision is at %q", rel)
	}
}

func TestEveryReasonIsAFixedKeyUsedOnce(t *testing.T) {
	seen := map[string]bool{}

	for _, k := range ReasonKeys() {
		if seen[k] || !regexp.MustCompile(`^[a-z]+\.[a-z_]+$`).MatchString(k) {
			t.Errorf("reason key %q", k)
		}

		seen[k] = true
	}
}

// ---- the folder ----

func TestTheManifestIsWrittenWholeAndReadBack(t *testing.T) {
	w := newWorld(t, 5)
	folder := t.TempDir()

	if _, err := ReadManifest(folder); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a folder with no office: %v", err)
	}

	if err := WriteManifest(folder, w.manifest); err != nil {
		t.Fatal(err)
	}

	w.with(1)

	if err := WriteManifest(folder, w.manifest); err != nil {
		t.Fatal(err)
	}

	got, err := ReadManifest(folder)
	if err != nil {
		t.Fatal(err)
	}

	if !believed(w, got).OK || got.Version != 2 {
		t.Errorf("read back version %d: %+v", got.Version, believed(w, got))
	}

	entries, _ := os.ReadDir(folder)
	if len(entries) != 1 || entries[0].Name() != ManifestFile {
		t.Errorf("the folder holds %v: a temporary file was left", entries)
	}

	if info, _ := os.Stat(filepath.Join(folder, ManifestFile)); info.Mode().Perm() != 0o644 && os.PathSeparator == '/' {
		t.Errorf("office.json is %o", info.Mode().Perm())
	}

	// An unsigned manifest is not written.
	if err := WriteManifest(folder, w.manifest.next(t0)); Why(err) != HeldSignature {
		t.Errorf("an unsigned manifest: %v", err)
	}

	// A folder that is away is not made anew.
	away := filepath.Join(folder, "not", "here")
	if err := WriteManifest(away, w.manifest); err == nil {
		t.Error("the manifest was written into a folder that is not there")
	}

	if _, err := os.Stat(filepath.Join(folder, "not")); err == nil {
		t.Error("the missing office folder was made")
	}
}

func TestAHundredMegabyteManifestIsRefusedUnread(t *testing.T) {
	folder := t.TempDir()

	f, err := os.Create(filepath.Join(folder, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}

	// A hole of 100 MB: its size is real, and nothing is written.
	if err := f.Truncate(100 << 20); err != nil {
		t.Fatal(err)
	}

	f.Close()

	began := time.Now()

	if _, err := ReadManifest(folder); Why(err) != FileTooBig {
		t.Fatalf("a manifest of 100 MB: %v", err)
	}

	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("refusing it took %s: it was read", took)
	}

	// One byte over, and exactly the limit.
	if err := os.WriteFile(filepath.Join(folder, "edge"), make([]byte, MaxSmall+1), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := ReadFile(folder, "edge", MaxSmall); Why(err) != FileTooBig {
		t.Errorf("one byte over: %v", err)
	}

	if raw, err := ReadFile(folder, "edge", MaxSmall+1); err != nil || len(raw) != MaxSmall+1 {
		t.Errorf("exactly the limit: %v", err)
	}
}

func TestALinkInTheOfficeFolderIsNeverFollowed(t *testing.T) {
	w := newWorld(t, 5)
	folder := t.TempDir()
	outside := t.TempDir()

	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(folder, "joins")); err != nil {
		t.Skipf("this system does not let a test make a link: %v", err)
	}

	untouched := func(what string) {
		t.Helper()

		entries, _ := os.ReadDir(outside)
		raw, _ := os.ReadFile(victim)

		if len(entries) != 1 || string(raw) != "mine" {
			t.Fatalf("%s reached outside the office folder: %v, %q", what, entries, raw)
		}
	}

	// A folder of the office that is a link to somewhere else.
	j, _ := join(t, "Sam")

	if err := WriteJoin(folder, j); Why(err) != FileLink {
		t.Errorf("a join written through a linked folder: %v", err)
	}

	untouched("writing a join")

	if _, _, err := ReadJoins(folder); Why(err) != FileLink {
		t.Errorf("joins read through a linked folder: %v", err)
	}

	if err := RemoveFile(folder, "joins/victim.txt"); Why(err) != FileLink {
		t.Errorf("a removal through a linked folder: %v", err)
	}

	untouched("removing")

	// The manifest itself a link to a file outside.
	if err := os.Symlink(victim, filepath.Join(folder, ManifestFile)); err != nil {
		t.Fatal(err)
	}

	if err := WriteManifest(folder, w.manifest); Why(err) != FileLink {
		t.Errorf("the manifest written over a link: %v", err)
	}

	untouched("writing the manifest")

	if _, err := ReadManifest(folder); Why(err) != FileLink {
		t.Errorf("the manifest read through a link: %v", err)
	}

	if err := AppendFile(folder, ManifestFile, []byte("x")); Why(err) != FileLink {
		t.Errorf("appending through a link: %v", err)
	}

	untouched("appending")

	// A link deeper down, and a link that points nowhere.
	if err := os.MkdirAll(filepath.Join(folder, "library"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(folder, "library", "entries")); err != nil {
		t.Fatal(err)
	}

	if err := WriteFile(folder, "library/entries/e1.json", []byte("{}")); Why(err) != FileLink {
		t.Errorf("a write through a link two folders down: %v", err)
	}

	if err := os.Symlink(filepath.Join(outside, "made-by-the-write"), filepath.Join(folder, "audit")); err != nil {
		t.Fatal(err)
	}

	if err := AppendFile(folder, "audit/s1.jsonl", []byte("x\n")); Why(err) != FileLink {
		t.Errorf("a write through a link that points nowhere: %v", err)
	}

	untouched("writing through deeper links")

	// A link is not listed as a file, and removing one removes the link.
	if err := os.Remove(filepath.Join(folder, "joins")); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(folder, "joins"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(victim, filepath.Join(folder, "joins", "s1.json")); err != nil {
		t.Fatal(err)
	}

	if joins, refused, err := ReadJoins(folder); err != nil || len(joins) != 0 || len(refused) != 0 {
		t.Errorf("a linked join was listed: %v %v %v", joins, refused, err)
	}

	if err := RemoveJoin(folder, "s1"); err != nil {
		t.Errorf("removing a link: %v", err)
	}

	untouched("removing a link")

	// The office folder itself may be reached through a link: the person
	// chose it.
	real := t.TempDir()
	through := filepath.Join(t.TempDir(), "office")

	if err := os.Symlink(real, through); err != nil {
		t.Fatal(err)
	}

	if err := WriteManifest(through, w.manifest); err != nil {
		t.Errorf("an office folder reached through a link: %v", err)
	}

	if _, err := ReadManifest(real); err != nil {
		t.Errorf("and read where it really is: %v", err)
	}
}

func TestAJoinIsBelievedOnlyUnderItsOwnNameAndKey(t *testing.T) {
	folder := t.TempDir()

	sam, _ := join(t, "Sam")

	// Kim's request is the older one.
	_, kimKey, _ := NewKey()
	kim, _ := NewJoin("Kim", kimKey, t0.Add(-time.Hour))

	for _, j := range []Join{sam, kim} {
		if err := WriteJoin(folder, j); err != nil {
			t.Fatal(err)
		}
	}

	// A file whose name says one seat and whose content says another.
	raw, _ := json.Marshal(sam)
	write := func(name string, content []byte) {
		t.Helper()

		if err := os.WriteFile(filepath.Join(folder, "joins", name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("s-somebody-else.json", raw)

	changed := sam
	changed.Name = "Mallory"
	changedRaw, _ := json.Marshal(changed)
	write("s-changed.json", changedRaw)

	write("s-words.json", []byte("let me in"))
	write("s-extra.json", []byte(strings.Replace(string(raw), `{"seat"`, `{"role":"admin","seat"`, 1)))
	write("Not An Id.json", raw)
	write("notes.txt", []byte("hello"))
	write("s-big.json", make([]byte, MaxSmall+1))

	if err := os.Mkdir(filepath.Join(folder, "joins", "s-folder.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	joins, refused, err := ReadJoins(folder)
	if err != nil {
		t.Fatal(err)
	}

	if len(joins) != 2 || joins[0].Seat != kim.Seat || joins[1].Seat != sam.Seat {
		t.Fatalf("the requests are %+v", joins)
	}

	want := map[string]string{
		"s-somebody-else.json": JoinName, "s-changed.json": BadJoin, "s-words.json": BadJoin, "s-extra.json": BadJoin,
		"Not An Id.json": FileName, "notes.txt": FileName, "s-big.json": FileTooBig,
	}

	if len(refused) != len(want) {
		t.Errorf("refused %+v", refused)
	}

	for _, r := range refused {
		if want[r.Name] != r.Why {
			t.Errorf("%s was refused as %q, want %q", r.Name, r.Why, want[r.Name])
		}
	}

	if err := WriteJoin(folder, changed); Why(err) != BadJoin {
		t.Errorf("a changed request was written: %v", err)
	}

	if err := RemoveJoin(folder, kim.Seat); err != nil {
		t.Fatal(err)
	}

	if err := RemoveJoin(folder, kim.Seat); err != nil {
		t.Errorf("removing what is gone: %v", err)
	}

	if joins, _, _ := ReadJoins(folder); len(joins) != 1 || joins[0].Seat != sam.Seat {
		t.Errorf("after one was removed: %+v", joins)
	}
}

func TestAFolderThatIsAwayIsAnErrorAndAnEmptyOneIsNot(t *testing.T) {
	folder := t.TempDir()

	if joins, refused, err := ReadJoins(folder); err != nil || joins != nil || refused != nil {
		t.Errorf("an office with no joins yet: %v %v %v", joins, refused, err)
	}

	away := filepath.Join(folder, "unplugged")

	if _, _, err := ReadJoins(away); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a folder that is away: %v", err)
	}

	if _, err := ReadManifest(away); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a manifest in a folder that is away: %v", err)
	}

	if err := AppendFile(away, "audit/s1.jsonl", []byte("x\n")); err == nil {
		t.Error("appended into a folder that is away")
	}

	if Why(errors.New("disk")) != "" {
		t.Error("an error of the disk has a reason key")
	}

	// Paths with parts that are not plain names never reach the disk.
	for _, rel := range []string{"../x", "a/../../x", "/etc/passwd", "a//b", "", ".", "joins/.hidden"} {
		if err := WriteFile(folder, rel, []byte("x")); Why(err) != FileName {
			t.Errorf("write to %q: %v", rel, err)
		}

		if _, err := ReadFile(folder, rel, 10); Why(err) != FileName {
			t.Errorf("read of %q: %v", rel, err)
		}

		if err := RemoveFile(folder, rel); Why(err) != FileName {
			t.Errorf("removal of %q: %v", rel, err)
		}
	}

	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("the refused writes left %v", entries)
	}
}

/*
 * The review's finding 1: accepting names the key the admin was shown.
 */
func TestAcceptingARequestThatIsNotTheOneShownIsRefused(t *testing.T) {
	w := newWorld(t, 5)

	_, priv, _ := NewKey()
	j, _ := NewJoin("Ann", priv, t0)

	// Somebody writes their own request under Ann's seat.
	_, theirs, _ := NewKey()
	swapped, _ := NewJoin("Ann", theirs, t0)
	swapped.Seat, swapped.Sig = j.Seat, ""

	raw, _ := swapped.signedBytes()
	swapped.Sig, _ = Sign(theirs, PurposeJoin, raw)

	if err := swapped.Verify(); err != nil {
		t.Fatal(err)
	}

	for name, shown := range map[string]string{"the short form": Fingerprint(j.Key), "the whole key": string(j.Key), "nothing": ""} {
		if _, err := w.manifest.Accept(swapped, shown, Approver, true, t0); Why(err) != JoinSwapped {
			t.Errorf("a swapped request accepted against %s: %v", name, err)
		}
	}

	for name, shown := range map[string]string{"the short form": Fingerprint(j.Key), "the whole key": string(j.Key)} {
		m, err := w.manifest.Accept(j, shown, Approver, true, t0)
		if err != nil {
			t.Fatalf("the request that was shown, by %s: %v", name, err)
		}

		if in, ok := m.SeatByID(j.Seat); !ok || in.Key != j.Key {
			t.Errorf("accepted with another key: %+v", in)
		}
	}
}
