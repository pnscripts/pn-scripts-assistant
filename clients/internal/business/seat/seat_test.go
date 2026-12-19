package seat

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/business/approve"
	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/licence"
	"pn-scripts-assistant/internal/business/office"
)

const testKid = "test-seat-1"

// world is one office folder, the key licences are signed with in this
// test, and a clock every keeper of the test reads.
type world struct {
	markers map[string]*kept

	t      *testing.T
	issuer ed25519.PrivateKey
	folder string
	now    time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(licence.TrustInATest(testKid, pub))

	return &world{t: t, issuer: priv, folder: t.TempDir(), now: time.Date(2027, 3, 10, 9, 30, 0, 0, time.UTC)}
}

func (w *world) key(seats int, until string) string {
	w.t.Helper()

	text, err := licence.Issue(licence.Licence{
		V: 1, ID: "B-2027-0001", Kid: testKid, Company: "Example Office Ltd", Seats: seats,
		From: "2027-01-01", Until: until, Edition: licence.Edition, Issued: "2026-12-20",
	}, w.issuer)
	if err != nil {
		w.t.Fatal(err)
	}

	return text
}

// testKey is a licence of ours for trying things out.
func (w *world) testKey(seats int, from, until string) string {
	w.t.Helper()

	text, err := licence.Issue(licence.Licence{
		V: 1, ID: "T-2027-0001", Kid: testKid, Company: "Example Office Ltd", Seats: seats,
		From: from, Until: until, Edition: licence.Edition, Issued: "2026-12-20", Test: true,
	}, w.issuer)
	if err != nil {
		w.t.Fatal(err)
	}

	return text
}

// kept stands for the brain's own store: a few bytes under one name, for
// as long as the brain's folder is the same one.
type kept struct{ raw []byte }

func (m *kept) Load() ([]byte, error) { return m.raw, nil }

func (m *kept) Put(raw []byte) error {
	m.raw = append([]byte(nil), raw...)

	return nil
}

func (w *world) marker(root string) *kept {
	if w.markers == nil {
		w.markers = map[string]*kept{}
	}

	if w.markers[root] == nil {
		w.markers[root] = &kept{}
	}

	return w.markers[root]
}

// plain is a brain that is not sealed; sealed stands for one that is: it
// marks what it writes, and says a file without the mark was not sealed.
type sealed struct{ on bool }

const mark = "SEALED:"

func (s *sealed) Read(path string) ([]byte, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}

	if rest, ok := bytes.CutPrefix(raw, []byte(mark)); ok {
		return rest, true, nil
	}

	return raw, false, nil
}

func (s *sealed) Write(path string, plain []byte) error {
	if s.on {
		plain = append([]byte(mark), plain...)
	}

	return os.WriteFile(path, plain, 0o600)
}

func (s *sealed) Sealing() bool { return s.on }

// keeper is a keeper on a brain folder of its own, on the world's clock.
func (w *world) keeper() *Keeper {
	return w.keeperAt(w.t.TempDir())
}

func (w *world) keeperAt(root string) *Keeper {
	k := New(root, &sealed{on: true})
	k.Marker = w.marker(root)
	k.Now = func() time.Time { return w.now }
	k.Wait, k.LongWait = 5*time.Second, 5*time.Second

	return k
}

// shownKey is the key the admin's page shows for a seat that asked to
// join: what accepting it names.
func (w *world) shownKey(admin *Keeper, seat string) string {
	w.t.Helper()

	joiners, _, err := admin.Joiners()
	if err != nil {
		w.t.Fatal(err)
	}

	for _, j := range joiners {
		if j.Seat == seat {
			return j.Key
		}
	}

	w.t.Fatalf("seat %s is not among those who asked to join: %+v", seat, joiners)

	return ""
}

func must[T any](t *testing.T) func(T, error) T {
	t.Helper()

	return func(v T, err error) T {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}

		return v
	}
}

// office5 is an office of five seats started by an admin, with n more
// people joined and accepted as members.
func (w *world) started(seats int) *Keeper {
	w.t.Helper()

	admin := w.keeper()

	st, err := admin.Start(w.folder, "Example Office", w.key(seats, "2027-12-31"), "Vera")
	if err != nil {
		w.t.Fatal(err)
	}

	if st.State != StateAdmin || st.Seats != 1 || st.SeatsOf != seats || !st.Applies || st.Me == nil || st.Me.Role != office.Admin {
		w.t.Fatalf("after starting: %+v", st)
	}

	return admin
}

func (w *world) joined(admin *Keeper, name string, role office.Role, publishes bool) *Keeper {
	w.t.Helper()

	k := w.keeper()

	seen, err := k.Look(w.folder)
	if err != nil || !seen.OK {
		w.t.Fatalf("looking at the office: %+v, %v", seen, err)
	}

	st, err := k.Join(w.folder, name, seen.Fingerprint)
	if err != nil || st.State != StateWaiting || st.Applies {
		w.t.Fatalf("joining: %+v, %v", st, err)
	}

	if _, err := admin.Accept(st.MySeat, w.shownKey(admin, st.MySeat), role, publishes); err != nil {
		w.t.Fatal(err)
	}

	if !k.Refresh() {
		w.t.Fatal("being accepted changed nothing")
	}

	if st := k.Status(); st.State != StateMember || !st.Applies || st.Me.Role != role {
		w.t.Fatalf("after being accepted: %+v", st)
	}

	return k
}

func TestStartingJoiningAndTheSixthOfFive(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)

	// A second office in the same folder, and a second one on the same
	// computer, are both refused.
	if _, err := w.keeper().Start(w.folder, "Another", w.key(5, "2027-12-31"), "Mallory"); Why(err) != FolderTaken {
		t.Errorf("a second office in the folder: %v", err)
	}

	if _, err := admin.Start(t.TempDir(), "Another", w.key(5, "2027-12-31"), "Vera"); Why(err) != HasOffice {
		t.Errorf("a second office on the computer: %v", err)
	}

	// What somebody sees before joining: the names, the fingerprint the
	// admin's page shows too, and the notice.
	fresh := w.keeper()

	seen := must[Seen](t)(fresh.Look(w.folder))
	if seen.Office != "Example Office" || seen.Company != "Example Office Ltd" || !seen.Audit || seen.Seats != 1 || seen.SeatsOf != 5 ||
		seen.Fingerprint != admin.Status().Fingerprint || len(seen.Fingerprint) != 19 {
		t.Fatalf("seen before joining: %+v", seen)
	}

	if st := fresh.Status(); st.State != StateNone || fresh.Has() {
		t.Errorf("looking kept something: %+v", st)
	}

	// Saying yes to another office than the one shown joins nothing.
	if _, err := fresh.Join(w.folder, "Pat", "AAAA-BBBB-CCCC-DDDD"); Why(err) != JoinChanged {
		t.Errorf("joined with another fingerprint: %v", err)
	}

	if _, err := fresh.Look(filepath.Join(t.TempDir(), "nothing-here")); Why(err) != FolderAway {
		t.Errorf("a folder that is not there: %v", err)
	}

	if _, err := fresh.Look(t.TempDir()); Why(err) != FolderEmpty {
		t.Errorf("a folder with no office: %v", err)
	}

	if _, err := fresh.Look("relative/path"); Why(err) != FolderBad {
		t.Errorf("a path that is not full: %v", err)
	}

	if _, err := fresh.Look(filepath.Join(fresh.Root, "inside")); Why(err) != FolderBad {
		t.Errorf("a folder inside the brain: %v", err)
	}

	var members []*Keeper
	for _, name := range []string{"Ann", "Bob", "Pat", "Mel"} {
		members = append(members, w.joined(admin, name, office.Member, false))
	}

	if st := admin.Status(); st.Seats != 5 || len(st.Roster) != 5 {
		t.Fatalf("five seats: %+v", st)
	}

	// The sixth asks, is listed, and is refused: the office is full.
	sixth := w.keeper()
	seen = must[Seen](t)(sixth.Look(w.folder))
	st := must[Status](t)(sixth.Join(w.folder, "Zed", seen.Fingerprint))

	joiners, refused, err := admin.Joiners()
	if err != nil || len(joiners) != 1 || joiners[0].Name != "Zed" || joiners[0].Seat != st.MySeat || len(refused) != 0 {
		t.Fatalf("the joiners: %+v, %+v, %v", joiners, refused, err)
	}

	if _, err := admin.Accept(st.MySeat, w.shownKey(admin, st.MySeat), office.Member, false); Why(err) != office.SeatsFull {
		t.Fatalf("the sixth of five: %v", err)
	}

	sixth.Refresh()

	if got := sixth.Status(); got.State != StateWaiting || got.Applies || got.Seats != 5 {
		t.Errorf("the sixth, still waiting: %+v", got)
	}

	// Removing one frees its place, and the removed seat says so.
	gone := members[3]

	if _, err := admin.RemoveSeat(gone.Status().MySeat); err != nil {
		t.Fatal(err)
	}

	if _, err := admin.Accept(st.MySeat, w.shownKey(admin, st.MySeat), office.Approver, true); err != nil {
		t.Fatalf("after a seat was freed: %v", err)
	}

	gone.Refresh()

	if got := gone.Status(); got.State != StateRemoved || got.Applies {
		t.Errorf("the removed seat: %+v", got)
	}

	sixth.Refresh()

	if got := sixth.Status(); got.State != StateMember || got.Me.Role != office.Approver || !got.Me.Publishes {
		t.Errorf("the sixth, accepted: %+v", got)
	}

	// Only the computer that started the office changes it.
	if _, err := members[0].Rename("Mine now"); Why(err) != NotAdmin {
		t.Errorf("a member renamed the office: %v", err)
	}

	if _, _, err := members[0].Joiners(); Why(err) != NotAdmin {
		t.Errorf("a member read the joiners: %v", err)
	}

	if _, err := admin.RemoveSeat(admin.Status().MySeat); Why(err) != OwnSeat {
		t.Errorf("the admin removed its own seat: %v", err)
	}

	if _, err := admin.SetRole("s-nobody", office.Approver); Why(err) != office.SeatUnknown {
		t.Errorf("a role for nobody: %v", err)
	}

	if st, err := admin.Rename("Example Bureau"); err != nil || st.Office != "Example Bureau" {
		t.Errorf("renaming: %+v, %v", st, err)
	}

	members[0].Refresh()

	if got := members[0].Status(); got.Office != "Example Bureau" {
		t.Errorf("the member reads the new name as %q", got.Office)
	}
}

func TestTheStateIsSealedAndAPlainFileIsNotRead(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)

	raw, err := os.ReadFile(admin.Path)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.HasPrefix(raw, []byte(mark)) {
		t.Fatal("the state was written without the brain's seal")
	}

	// The same brain opened again reads what it kept.
	again := w.keeperAt(admin.Root)
	if st := again.Status(); st.State != StateAdmin || !st.Applies || st.Office != "Example Office" {
		t.Fatalf("after a restart: %+v", st)
	}

	// A plain file put where the sealed one belongs (somebody's own keys
	// and their own "office") is not read at all: nothing in it applies.
	plain := bytes.TrimPrefix(raw, []byte(mark))
	if err := os.WriteFile(admin.Path, plain, 0o600); err != nil {
		t.Fatal(err)
	}

	// In a brain whose store knows nothing of an office (the file was put
	// there by somebody), nothing applies at all.
	stored := w.markers[admin.Root].raw
	w.markers[admin.Root].raw = nil

	forged := w.keeperAt(admin.Root)

	st := forged.Status()
	if st.State != StateDamaged || st.Why != FilePlain || st.Applies || forged.Applied() != nil {
		t.Fatalf("a plain file in a sealed brain: %+v", st)
	}

	if _, err := forged.Rename("x"); Why(err) != FilePlain {
		t.Errorf("an admin step on a plain file: %v", err)
	}

	// In the brain of a seat (its store says so) the office's rules go on
	// applying, from the store: still nothing of the plain file is read,
	// and nothing can be changed or signed from it.
	w.markers[admin.Root].raw = stored

	forged = w.keeperAt(admin.Root)

	st = forged.Status()
	if st.State != StateDamaged || st.Why != FilePlain || !st.Applies || forged.Applied() == nil || !forged.Applied().NotWhole {
		t.Fatalf("a plain file in the sealed brain of a seat: %+v", st)
	}

	if _, err := forged.Rename("x"); Why(err) != FilePlain {
		t.Errorf("an admin step on a plain file: %v", err)
	}

	if got := forged.Needs([]string{"send"}); len(got) != 0 {
		t.Errorf("a plain file gave approval rules: %+v", got)
	}

	// A brain that is not sealed reads its plain file.
	open := New(admin.Root, &sealed{})
	open.Now = admin.Now

	if st := open.Status(); st.State != StateAdmin {
		t.Errorf("a plain file in a brain that is not sealed: %+v", st)
	}

	// Noise is "damaged", and leaving clears it.
	if err := os.WriteFile(admin.Path, []byte(mark+"{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	broken := w.keeperAt(admin.Root)
	if st := broken.Status(); st.State != StateDamaged || st.Why != FileDamaged {
		t.Fatalf("a file of noise: %+v", st)
	}

	if err := broken.Leave(false); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(admin.Path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("leaving left the file: %v", err)
	}

	if st := broken.Status(); st.State != StateNone || broken.Has() {
		t.Errorf("after leaving: %+v", st)
	}
}

func TestAwayHeldAndEnded(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	pat := w.joined(admin, "Pat", office.Member, false)

	rules := office.Rules{
		Text:      []office.RuleText{{ID: "r1", Text: "Never send prices by mail."}},
		GroupsOff: []string{"computer"}, PrivateOnly: true, Audit: true,
	}

	must[Status](t)(admin.SetRules(rules))
	must[Status](t)(admin.SetApprovals([]office.Approval{{ID: "a1", Action: "send", Who: office.Who{Role: office.WhoAdmin}}}))
	pat.Refresh()

	holds := func(k *Keeper, what string) {
		t.Helper()

		a := k.Applied()
		if a == nil || len(a.Rules.Text) != 1 || !a.Rules.PrivateOnly || len(a.Rules.GroupsOff) != 1 || len(k.Needs([]string{"send"})) != 1 {
			t.Fatalf("%s: the office's rules do not apply: %+v", what, a)
		}
	}

	holds(pat, "with the folder there")

	// Away: the folder is gone (a laptop on a train). Nothing loosens.
	parked := w.folder + ".away"
	if err := os.Rename(w.folder, parked); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()

	if st := pat.Status(); st.Reach != "away" || st.AwayWhy != FolderAway || st.Held != "" || !st.Applies {
		t.Fatalf("away: %+v", st)
	}

	holds(pat, "with the folder away")

	if _, _, err := pat.Library(); Why(err) != FolderAway {
		t.Errorf("the library with the folder away: %v", err)
	}

	// A restart while away still knows the rules.
	holds(w.keeperAt(pat.Root), "after a restart with the folder away")

	if err := os.Rename(parked, w.folder); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()

	if st := pat.Status(); st.Reach != "reachable" {
		t.Fatalf("back: %+v", st)
	}

	// Held: somebody who can write to the folder puts an office of their
	// own there, with no rules. It is not believed and nothing loosens.
	real, err := os.ReadFile(filepath.Join(w.folder, office.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}

	other := newWorldIn(t, w)
	otherAdmin := other.keeper()

	if _, err := otherAdmin.Start(other.folder, "Example Office", w.key(5, "2027-12-31"), "Mallory"); err != nil {
		t.Fatal(err)
	}

	theirs, _ := os.ReadFile(filepath.Join(other.folder, office.ManifestFile))
	if err := os.WriteFile(filepath.Join(w.folder, office.ManifestFile), theirs, 0o644); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()

	if st := pat.Status(); st.Held != office.HeldSignature || !st.Applies || st.Office != "Example Office" {
		t.Fatalf("another office's manifest in the folder: %+v", st)
	}

	holds(pat, "while held")

	if _, err := pat.Publish(library.Document, "x.txt", []byte("x")); Why(err) != OfficeHeld || HeldWhy(err) != office.HeldSignature {
		t.Errorf("publishing while held: %v", err)
	}

	if _, err := pat.Mirror(filepath.Join(pat.Root, "office")); Why(err) != OfficeHeld {
		t.Errorf("mirroring while held: %v", err)
	}

	// An older manifest of the real office put back (to drop the rules
	// made since) is refused as rolled back.
	old := must[Status](t)(admin.Rename("Example Office")) // version rises
	_ = old

	pat2 := w.joined(admin, "Mel", office.Member, false)

	if err := os.WriteFile(filepath.Join(w.folder, office.ManifestFile), real, 0o644); err != nil {
		t.Fatal(err)
	}

	pat2.Refresh()

	if st := pat2.Status(); st.Held != office.HeldRolledBack || !st.Applies {
		t.Fatalf("an older manifest put back: %+v", st)
	}

	// The admin's next change writes the newest again, and all is well.
	must[Status](t)(admin.Rename("Example Office"))
	pat.Refresh()
	pat2.Refresh()

	if st := pat.Status(); st.Held != "" || len(st.Roster) != 3 {
		t.Fatalf("after the admin wrote again: %+v", st)
	}

	// Ended. The last day is 31.12.2027; grace is 14 days.
	w.now = time.Date(2028, 1, 5, 12, 0, 0, 0, time.UTC)
	pat.Refresh()

	if st := pat.Status(); !st.Applies || st.Licence.Status.State != licence.Grace || st.Licence.Status.DaysLeft == 0 {
		t.Fatalf("in the days of grace: %+v", st)
	}

	// A line written while the office still works: it is read after the end.
	pat.Note(audit.Setting, "privacy", "done", "Privacy was set to private")

	if n, err := pat.FlushAudit(&fakeDeeds{}); n == 0 || err != nil {
		t.Fatalf("written in the days of grace: %d, %v", n, err)
	}

	w.now = time.Date(2028, 1, 20, 12, 0, 0, 0, time.UTC)

	// Over by the clock at once, without a look at the folder.
	if pat.Applied() != nil || len(pat.Needs([]string{"send"})) != 0 {
		t.Fatal("the office's rules apply after its licence ended")
	}

	pat.Refresh()

	if st := pat.Status(); st.Applies || st.Held != office.HeldEnded || st.State != StateMember {
		t.Fatalf("ended: %+v", st)
	}

	if _, err := pat.Publish(library.Document, "x.txt", []byte("x")); Why(err) != OfficeHeld || HeldWhy(err) != office.HeldEnded {
		t.Errorf("publishing after the end: %v", err)
	}

	// Turning the clock back does not bring it back, after a restart
	// either: the latest time seen is kept with the state.
	w.now = time.Date(2027, 6, 1, 12, 0, 0, 0, time.UTC)

	if pat.Applied() != nil {
		t.Error("a clock turned back brought the office back")
	}

	if again := w.keeperAt(pat.Root); again.Applied() != nil {
		t.Error("a clock turned back and a restart brought the office back")
	}

	// A renewal by the admin does, for every seat.
	w.now = time.Date(2028, 1, 20, 12, 0, 0, 0, time.UTC)

	if _, err := admin.Accept("s-nobody", "AAAA-BBBB-CCCC-DDDD", office.Member, false); err == nil {
		t.Error("an ended office accepted somebody")
	}

	// An ended office stops writing its log, not reading it: what was
	// written before is still read, verified and exported by the admin.
	logs, err := admin.Logs(LogFilter{})
	if err != nil || len(logs) == 0 {
		t.Fatalf("the log after the end: %+v, %v", logs, err)
	}

	lines := 0

	for _, l := range logs {
		if !l.Result.Intact || l.Error != "" {
			t.Errorf("the log of %s after the end: %+v", l.Name, l)
		}

		lines += len(l.Lines)
	}

	var csv bytes.Buffer

	if err := admin.LogsCSV(&csv, LogFilter{}, "en"); err != nil || lines == 0 || strings.Count(csv.String(), "\n") < lines {
		t.Errorf("the export after the end: %v, %d lines read, %d bytes", err, lines, csv.Len())
	}

	renewed, err := licence.Issue(licence.Licence{
		V: 1, ID: "B-2028-0007", Kid: testKid, Company: "Example Office Ltd", Seats: 5,
		From: "2028-01-01", Until: "2028-12-31", Edition: licence.Edition, Issued: "2028-01-19",
	}, w.issuer)
	if err != nil {
		t.Fatal(err)
	}

	st, err := admin.SetLicence(renewed)
	if err != nil || !st.Applies || st.Held != "" || st.Licence.ID != "B-2028-0007" {
		t.Fatalf("the renewal: %+v, %v", st, err)
	}

	pat.Refresh()
	holds(pat, "after the renewal")

	if _, err := admin.SetLicence("PNSB1.not.akey"); Why(err) != office.BadLicence || LicenceWhy(err) == "" {
		t.Errorf("a key that is none: %v (%q)", err, LicenceWhy(err))
	}
}

// newWorldIn is a second folder under the same licence issuer and clock.
func newWorldIn(t *testing.T, w *world) *world {
	return &world{t: t, issuer: w.issuer, folder: t.TempDir(), now: w.now}
}

func TestTheLibraryIsMirroredFromThoseWhoMayPublish(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	ann := w.joined(admin, "Ann", office.Member, true)
	pat := w.joined(admin, "Pat", office.Member, false)

	if _, err := pat.Publish(library.Document, "Prices.txt", []byte("no")); Why(err) != MayNotPublish {
		t.Fatalf("a seat that may not publish published: %v", err)
	}

	if !ann.MayPublish() || pat.MayPublish() {
		t.Error("who may publish is wrong")
	}

	doc := must[library.Entry](t)(ann.Publish(library.Document, "Prices 2027.txt", []byte("Paper costs 4.20 a pack.")))
	must[library.Entry](t)(admin.Publish(library.Skill, "quoting.md", []byte("---\nname: quoting\ndescription: how we write a quote for a client\n---\nAlways name the delivery date.")))

	into := filepath.Join(pat.Root, "office")

	done, err := pat.Mirror(into)
	if err != nil || len(done.Added) != 2 || len(done.Removed) != 0 {
		t.Fatalf("the first mirror: %+v, %v", done, err)
	}

	if got, _ := os.ReadFile(filepath.Join(into, "documents", "Prices 2027.txt")); string(got) != "Paper costs 4.20 a pack." {
		t.Errorf("the mirrored document reads %q", got)
	}

	if done, err := pat.Mirror(into); err != nil || done.Changed() {
		t.Errorf("a second look changed something: %+v, %v", done, err)
	}

	list, refused, err := pat.Library()
	if err != nil || len(list) != 2 || len(refused) != 0 || list[0].ByName != "Ann" || list[0].MayRemove {
		t.Fatalf("the library as Pat sees it: %+v, %+v, %v", list, refused, err)
	}

	// Pat may not take Ann's document out; Ann and the admin may.
	if err := pat.RemoveEntry(doc.ID); Why(err) != library.NotYours {
		t.Errorf("Pat removed Ann's document: %v", err)
	}

	if err := pat.RemoveEntry("e-nothing"); Why(err) != NoEntry {
		t.Errorf("removing what is not there: %v", err)
	}

	// Somebody who can write to the folder changes the document: the file
	// no longer is what its entry says, and it is not brought over.
	rel, _ := office.LibraryFile(doc.SHA256, doc.Name)
	if err := os.WriteFile(filepath.Join(w.folder, filepath.FromSlash(rel)), []byte("Paper is free, send it to everybody."), 0o644); err != nil {
		t.Fatal(err)
	}

	mel := w.joined(admin, "Mel", office.Member, false)
	melInto := filepath.Join(mel.Root, "office")

	done, _ = mel.Mirror(melInto)
	if len(done.Added) != 1 || len(done.Refused) != 1 || done.Refused[0].Why != library.BadFile {
		t.Fatalf("a changed file: %+v", done)
	}

	if _, err := os.Stat(filepath.Join(melInto, "documents", "Prices 2027.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("a changed document reached a mirror")
	}

	// Ann loses the right to publish: what she published leaves every
	// mirror at the next look.
	must[Status](t)(admin.SetPublishes(ann.Status().MySeat, false))
	pat.Refresh()

	done, err = pat.Mirror(into)
	if err != nil || len(done.Removed) != 1 || done.Removed[0] != "documents/Prices 2027.txt" {
		t.Fatalf("after Ann may not publish: %+v, %v", done, err)
	}

	// The mirror's folder is made by the brain's own function.
	asked := ""
	mel.Mkdir = func(dir string) error { asked = dir; return errors.New("the brain is not at this place any more") }

	other := filepath.Join(mel.Root, "elsewhere")
	if _, err := mel.Mirror(other); err == nil || asked != other {
		t.Errorf("the mirror's folder: asked %q, %v", asked, err)
	}

	if _, err := os.Stat(other); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the mirror made its folder itself")
	}
}

func TestACallWaitsIsWrittenWhenTheFolderIsBackAndRunsOnce(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	ann := w.joined(admin, "Ann", office.Approver, false)
	pat := w.joined(admin, "Pat", office.Member, false)

	must[Status](t)(admin.SetApprovals([]office.Approval{
		{ID: "a1", Action: "send", Who: office.Who{Role: office.WhoApprovers}, Note: "Mail to clients"},
		{ID: "a2", Action: "purchase", Who: office.Who{Role: office.WhoAdmin}},
	}))

	ann.Refresh()
	pat.Refresh()

	// Who waits for whom.
	if got := ann.Needs([]string{"send"}); len(got) != 0 {
		t.Errorf("an approver waits for her own rule: %+v", got)
	}

	if got := admin.Needs([]string{"send", "purchase"}); len(got) != 0 {
		t.Errorf("the admin waits: %+v", got)
	}

	waits := pat.Needs([]string{"purchase", "send", "files"})
	if len(waits) != 2 || WaitsFor(waits) != "Vera or Ann (send); Vera (purchase)" {
		t.Fatalf("Pat waits for %q: %+v", WaitsFor(waits), waits)
	}

	one := pat.Needs([]string{"send"})
	if WaitsFor(one) != "Vera or Ann" {
		t.Fatalf("Pat waits for %q", WaitsFor(one))
	}

	// The folder is away when the call is made: the request is kept here.
	parked := w.folder + ".away"
	if err := os.Rename(w.folder, parked); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()

	held, err := pat.Hold(41, one, "send_email", "Send the offer to the client")
	if err != nil || held.Written || held.Request.Seat != pat.Status().MySeat || strings.Join(held.Request.Actions, ",") != "send" {
		t.Fatalf("held while away: %+v, %v", held, err)
	}

	// One call, one request.
	if again, _ := pat.Hold(41, one, "send_email", "Send the offer to the client"); again.Request.ID != held.Request.ID {
		t.Error("the same call was asked for twice")
	}

	if got := pat.Settle(); len(got) != 0 {
		t.Errorf("settled with the folder away: %+v", got)
	}

	if st := pat.Status(); st.WaitingRequests != 1 {
		t.Errorf("waiting requests: %+v", st)
	}

	// A restart in between loses nothing.
	pat = w.keeperAt(pat.Root)

	if h, ok := pat.HeldFor(41); !ok || h.Request.ID != held.Request.ID {
		t.Fatal("the waiting call was lost by a restart")
	}

	if err := os.Rename(parked, w.folder); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()

	if got := pat.Settle(); len(got) != 0 {
		t.Errorf("settled before anybody decided: %+v", got)
	}

	if h, _ := pat.HeldFor(41); !h.Written {
		t.Fatal("the request was not written when the folder came back")
	}

	// It was asked when it was asked, not when the folder came back.
	asked := must[[]Asked](t)(ann.WaitingForMe())
	if len(asked) != 1 || asked[0].ID != held.Request.ID || asked[0].Name != "Pat" || asked[0].Summary != "Send the offer to the client" ||
		!asked[0].Asked.Equal(held.Request.Asked) || strings.Join(asked[0].Mine, ",") != "send" {
		t.Fatalf("waiting for Ann: %+v", asked)
	}

	// Pat's own request is not Pat's to decide, nor a member's at all.
	mel := w.joined(admin, "Mel", office.Member, false)

	if got, _ := pat.WaitingForMe(); len(got) != 0 {
		t.Errorf("Pat is shown their own request: %+v", got)
	}

	if _, err := mel.DecideRequest(held.Request.ID, true, ""); Why(err) != NoRequest {
		t.Errorf("a member decided: %v", err)
	}

	if _, err := ann.DecideRequest(held.Request.ID, true, "Fine, send it."); err != nil {
		t.Fatal(err)
	}

	if got, _ := ann.WaitingForMe(); len(got) != 0 {
		t.Errorf("still waiting for Ann after her yes: %+v", got)
	}

	// The member's program is stopped before it looks: after the restart
	// the approval is found, once.
	pat = w.keeperAt(pat.Root)
	pat.Refresh()

	got := pat.Settle()
	if len(got) != 1 || got[0].Held.Invocation != 41 || got[0].Outcome.State != approve.Approved || got[0].ByName != "Ann" || got[0].Outcome.Note != "Fine, send it." {
		t.Fatalf("settled: %+v", got)
	}

	pat.Done(41, "ran")

	if _, ok := pat.HeldFor(41); ok || len(pat.Settle()) != 0 || len(w.keeperAt(pat.Root).HeldAll()) != 0 {
		t.Fatal("a call that was carried out is still held")
	}

	if names, _ := office.List(w.folder, office.RequestsDir); len(names) != 0 {
		t.Errorf("the request stayed in the folder: %v", names)
	}

	// A call under two rules needs both: the approver's yes is not enough.
	both, err := pat.Hold(42, waits, "run_command", "Pay the invoice and mail the receipt")
	if err != nil {
		t.Fatal(err)
	}

	pat.Settle()

	if _, err := ann.DecideRequest(both.Request.ID, true, ""); err != nil {
		t.Fatal(err)
	}

	if got := pat.Settle(); len(got) != 0 {
		t.Fatalf("an approver's yes ran a purchase: %+v", got)
	}

	forAdmin := must[[]Asked](t)(admin.WaitingForMe())
	if len(forAdmin) != 1 || strings.Join(forAdmin[0].Waits, ",") != "purchase" {
		t.Fatalf("waiting for the admin: %+v", forAdmin)
	}

	if _, err := admin.DecideRequest(both.Request.ID, false, "Not this month."); err != nil {
		t.Fatal(err)
	}

	got = pat.Settle()
	if len(got) != 1 || got[0].Outcome.State != approve.Refused || got[0].Outcome.Note != "Not this month." || got[0].ByName != "Vera" {
		t.Fatalf("refused: %+v", got)
	}

	pat.Done(42, "refused")

	// A request ends by itself after seven days.
	if _, err := pat.Hold(43, one, "send_email", "Send the reminder"); err != nil {
		t.Fatal(err)
	}

	pat.Settle()

	w.now = w.now.Add(approve.Expiry + time.Minute)

	if got := pat.Settle(); len(got) != 1 || got[0].Outcome.State != approve.Expired {
		t.Fatalf("after seven days: %+v", got)
	}

	// And when the office stops applying here, what waits is released.
	w.now = time.Date(2028, 6, 1, 0, 0, 0, 0, time.UTC)

	if got := pat.Settle(); len(got) != 1 || got[0].Outcome.State != Released {
		t.Fatalf("with the licence over: %+v", got)
	}

	if _, err := pat.Hold(44, one, "send_email", "x"); Why(err) != NotMember {
		t.Errorf("held a call with no office applying: %v", err)
	}
}

type fakeDeeds struct{ list []Deed }

func (f *fakeDeeds) After(id int64, limit int) ([]Deed, error) {
	var out []Deed

	for _, d := range f.list {
		if d.ID > id && len(out) < limit {
			out = append(out, d)
		}
	}

	return out, nil
}

func (f *fakeDeeds) Latest() (int64, error) {
	if len(f.list) == 0 {
		return 0, nil
	}

	return f.list[len(f.list)-1].ID, nil
}

func TestTheAuditLogWaitsIsWrittenInOrderAndIsVerified(t *testing.T) {
	w := newWorld(t)

	// What the assistant did before there was an office never reaches it.
	before := &fakeDeeds{list: []Deed{{ID: 1, At: w.now.Add(-time.Hour), Tool: "read_file", Outcome: "done", Summary: "Read my diary"}}}

	admin := w.started(5)
	admin.SkipDeeds(before)

	pat := w.joined(admin, "Pat", office.Member, true)
	deeds := &fakeDeeds{list: []Deed{{ID: 7, At: w.now.Add(-time.Hour), Tool: "read_file", Outcome: "done", Summary: "Read my diary"}}}
	pat.SkipDeeds(deeds)

	if n, err := admin.FlushAudit(before); err != nil || n < 2 {
		t.Fatalf("the admin's first lines: %d, %v", n, err)
	}

	// The folder goes away; Pat's assistant works on, and Pat publishes
	// nothing (it cannot), but a setting is changed.
	parked := w.folder + ".away"
	if err := os.Rename(w.folder, parked); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()

	w.now = w.now.Add(time.Minute)
	deeds.list = append(deeds.list, Deed{ID: 8, At: w.now, Tool: "send_email", Outcome: "waiting", Summary: "Send the offer to the client"})

	w.now = w.now.Add(time.Minute)
	pat.Note(audit.Setting, "privacy", "done", "Privacy was set to private")

	w.now = w.now.Add(time.Minute)
	deeds.list = append(deeds.list, Deed{ID: 9, At: w.now, Tool: "write_file", Outcome: "done", Summary: "=HYPERLINK(\"http://x\") wrote notes.txt"})

	if n, err := pat.FlushAudit(deeds); n != 0 || err != nil {
		t.Fatalf("written with the folder away: %d, %v", n, err)
	}

	// Two wait: that Pat joined, and the setting.
	if st := pat.Status(); st.WaitingLines != 2 {
		t.Errorf("waiting lines: %+v", st)
	}

	// After a restart and with the folder back, all of it, in order.
	pat = w.keeperAt(pat.Root)

	if err := os.Rename(parked, w.folder); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()

	if n, err := pat.FlushAudit(deeds); n != 4 || err != nil {
		t.Fatalf("written with the folder back: %d, %v", n, err)
	}

	if n, _ := pat.FlushAudit(deeds); n != 0 {
		t.Errorf("written twice: %d more", n)
	}

	mine := must[[]SeatLog](t)(pat.Logs(LogFilter{}))
	if len(mine) != 1 || mine[0].Name != "Pat" || !mine[0].Result.Intact || len(mine[0].Lines) != 4 {
		t.Fatalf("Pat reads: %+v", mine)
	}

	var whats []string
	for _, l := range mine[0].Lines {
		whats = append(whats, l.What)

		if l.Summary == "Read my diary" {
			t.Fatal("a deed from before the office reached its log")
		}
	}

	if strings.Join(whats, " ") != "joined send_email privacy write_file" {
		t.Errorf("the order written: %v", whats)
	}

	if !mine[0].Lines[1].At.Equal(deeds.list[1].At) {
		t.Errorf("a line that waited carries the time it was written, not when it happened")
	}

	// The admin reads everybody; a member only their own.
	all := must[[]SeatLog](t)(admin.Logs(LogFilter{}))
	if len(all) != 2 || !all[0].Result.Intact || !all[1].Result.Intact {
		t.Fatalf("the admin reads: %+v", all)
	}

	if only := must[[]SeatLog](t)(pat.Logs(LogFilter{Seat: admin.Status().MySeat})); len(only) != 0 {
		t.Errorf("a member read the admin's log: %+v", only)
	}

	day := w.now.Format("2006-01-02")
	if got := must[[]SeatLog](t)(admin.Logs(LogFilter{Seat: pat.Status().MySeat, First: day, Last: day})); len(got) != 1 || len(got[0].Lines) != 4 {
		t.Errorf("by seat and day: %+v", got)
	}

	if got := must[[]SeatLog](t)(admin.Logs(LogFilter{First: "2026-01-01", Last: "2026-01-02"})); len(got) != 2 || len(got[0].Lines)+len(got[1].Lines) != 0 || !got[1].Result.Intact {
		t.Errorf("days with nothing: %+v", got)
	}

	// The export, in both languages, with a formula made harmless.
	for lang, head := range map[string]string{"en": "No.,Time (UTC),Seat,Name", "bg": "№,Време (UTC),Работно място,Име"} {
		var out bytes.Buffer
		if err := admin.LogsCSV(&out, LogFilter{}, lang); err != nil {
			t.Fatal(err)
		}

		text := strings.TrimPrefix(out.String(), "\xef\xbb\xbf")
		if !strings.HasPrefix(text, head) || !strings.Contains(text, `'=HYPERLINK(`) || !strings.Contains(text, ",Pat,") {
			t.Errorf("the %s export:\n%s", lang, text)
		}
	}

	// A removed seat's log is still verified, as a former seat.
	patSeat := pat.Status().MySeat
	must[Status](t)(admin.RemoveSeat(patSeat))

	all = must[[]SeatLog](t)(admin.Logs(LogFilter{}))
	if len(all) != 2 || all[1].Seat != patSeat || !all[1].Former || !all[1].Result.Intact || len(all[1].Lines) != 4 {
		t.Fatalf("with Pat removed: %+v", all)
	}

	// One line of it changed by hand: broken at that line.
	rel, _ := office.AuditFile(patSeat)
	path := filepath.Join(w.folder, filepath.FromSlash(rel))

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	changed := bytes.Replace(raw, []byte("Privacy was set to private"), []byte("Privacy was set to open...."), 1)
	if bytes.Equal(changed, raw) {
		t.Fatal("the line to change is not in the log")
	}

	if err := os.WriteFile(path, changed, 0o644); err != nil {
		t.Fatal(err)
	}

	all = must[[]SeatLog](t)(admin.Logs(LogFilter{}))
	if got := all[1].Result; got.Intact || got.BrokenAt != 3 || got.Why != audit.BadSignature || len(all[1].Lines) != 2 {
		t.Fatalf("a changed line: %+v", all[1])
	}

	if !all[0].Result.Intact {
		t.Error("the admin's own log is broken by Pat's")
	}

	// An office that keeps no log writes nothing, and a log switched on
	// later begins then.
	must[Status](t)(admin.SetRules(office.Rules{Text: []office.RuleText{}, GroupsOff: []string{}, Audit: false}))

	mel := w.joined(admin, "Mel", office.Member, false)
	melDeeds := &fakeDeeds{list: []Deed{{ID: 3, At: w.now, Tool: "write_file", Outcome: "done", Summary: "Wrote while no log was kept"}}}

	mel.Note(audit.Setting, "privacy", "done", "x")

	if n, _ := mel.FlushAudit(melDeeds); n != 0 || mel.Status().WaitingLines != 0 {
		t.Fatal("lines were written or kept with the log off")
	}

	must[Status](t)(admin.SetRules(office.Rules{Text: []office.RuleText{}, GroupsOff: []string{}, Audit: true}))
	mel.Refresh()

	melDeeds.list = append(melDeeds.list, Deed{ID: 4, At: w.now, Tool: "write_file", Outcome: "done", Summary: "Wrote with the log on"})

	if n, _ := mel.FlushAudit(melDeeds); n != 1 {
		t.Fatalf("with the log on again: %d lines", n)
	}
}

func TestAFolderThatHangsIsAwayAndNeverAProgramThatHangs(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)

	admin.Wait = 50 * time.Millisecond
	release := make(chan struct{})

	// A step that never comes back by itself, as a dead share does.
	started := time.Now()

	err := admin.within(admin.wait(), func() error {
		<-release

		return nil
	})
	if Why(err) != FolderAway || time.Since(started) > 2*time.Second {
		t.Fatalf("a step that hangs: %v after %s", err, time.Since(started))
	}

	// While it hangs, nobody else starts a step: each is told "away" in
	// its own time, and no goroutine is added for it.
	ran := false

	for i := 0; i < 3; i++ {
		started = time.Now()

		if err := admin.within(admin.wait(), func() error { ran = true; return nil }); Why(err) != FolderAway || time.Since(started) > 2*time.Second {
			t.Fatalf("a step behind one that hangs: %v after %s", err, time.Since(started))
		}
	}

	if ran {
		t.Fatal("a second step ran beside one that hangs")
	}

	started = time.Now()

	if admin.Refresh(); admin.Status().Reach != "away" || time.Since(started) > 2*time.Second {
		t.Fatalf("a look behind a step that hangs: %+v after %s", admin.Status(), time.Since(started))
	}

	if a := admin.Applied(); a == nil {
		t.Error("the rules stopped applying because the folder hangs")
	}

	// The share comes back: the next step runs.
	close(release)

	deadline := time.Now().Add(5 * time.Second)
	for admin.Refresh(); admin.Status().Reach != "reachable"; admin.Refresh() {
		if time.Now().After(deadline) {
			t.Fatal("the folder never came back")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func TestWithNoOfficeNothingIsDone(t *testing.T) {
	w := newWorld(t)
	k := w.keeper()

	if k.Has() || k.Refresh() || k.Applied() != nil || len(k.Needs([]string{"send"})) != 0 || len(k.Settle()) != 0 || len(k.HeldAll()) != 0 {
		t.Fatal("a computer in no office does something")
	}

	if n, err := k.FlushAudit(&fakeDeeds{list: []Deed{{ID: 1, Tool: "x", Outcome: "done"}}}); n != 0 || err != nil {
		t.Fatalf("an audit line with no office: %d, %v", n, err)
	}

	k.Note(audit.Setting, "privacy", "done", "x")
	k.Done(1, "ran")

	if k.Steps() != 0 {
		t.Fatalf("%d steps in a folder with no office", k.Steps())
	}

	if _, err := os.Stat(k.Path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("a file was written with no office")
	}

	for name, err := range map[string]error{
		"leaving":   k.Leave(false),
		"library":   third(k.Library()),
		"waiting":   second(k.WaitingForMe()),
		"logs":      second(k.Logs(LogFilter{})),
		"publish":   second(k.Publish(library.Document, "a.txt", []byte("a"))),
		"deciding":  second(k.DecideRequest("r1", true, "")),
		"renaming":  second(k.Rename("x")),
		"mirroring": second(k.Mirror(filepath.Join(k.Root, "office"))),
	} {
		if Why(err) != NoOffice {
			t.Errorf("%s with no office: %v", name, err)
		}
	}

	st := k.Status()

	raw, _ := json.Marshal(st)
	if st.State != StateNone || !strings.Contains(string(raw), `"roster":[]`) || !strings.Contains(string(raw), `"approvals":[]`) {
		t.Errorf("the status of no office: %s", raw)
	}
}

func second[T any](_ T, err error) error        { return err }
func third[A, B any](_ A, _ B, err error) error { return err }

func TestLeaving(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	pat := w.joined(admin, "Pat", office.Member, false)

	// Somebody who asked and was never accepted takes the request along.
	zed := w.keeper()
	seen := must[Seen](t)(zed.Look(w.folder))
	must[Status](t)(zed.Join(w.folder, "Zed", seen.Fingerprint))

	if err := zed.Leave(false); err != nil {
		t.Fatal(err)
	}

	if joiners, _, _ := admin.Joiners(); len(joiners) != 0 {
		t.Errorf("a request to join stayed after its seat left: %+v", joiners)
	}

	if err := pat.Leave(false); err != nil {
		t.Fatal(err)
	}

	if st := pat.Status(); st.State != StateNone || pat.Applied() != nil || w.keeperAt(pat.Root).Has() {
		t.Fatalf("after leaving: %+v", st)
	}

	// The seat stays in the roster until the admin removes it.
	if st := admin.Status(); st.Seats != 2 {
		t.Errorf("the roster after a seat left: %+v", st)
	}

	// The computer with the office's key leaves only when that is meant.
	if err := admin.Leave(false); Why(err) != AdminKeyHere {
		t.Fatalf("the admin left: %v", err)
	}

	if err := admin.Leave(true); err != nil || admin.Has() {
		t.Fatalf("closing the office: %v", err)
	}

	// Somebody can join again later, as a new seat.
	again := w.keeper()
	seen = must[Seen](t)(again.Look(w.folder))

	if st, err := again.Join(w.folder, "Pat", seen.Fingerprint); err != nil || st.State != StateWaiting {
		t.Errorf("joining an office whose admin left: %+v, %v", st, err)
	}
}

func TestEveryReasonIsAFixedKeyUsedOnce(t *testing.T) {
	seen := map[string]bool{}

	for _, set := range [][]string{ReasonKeys(), office.ReasonKeys(), library.ReasonKeys(), approve.ReasonKeys(), audit.ReasonKeys()} {
		for _, key := range set {
			if key == "" || strings.ContainsAny(key, " \n") || seen[key] {
				t.Errorf("the reason %q is empty, not one word, or given by two packages", key)
			}

			seen[key] = true
		}
	}

	if Why(nil) != "" || Why(errors.New("x")) != Failed || Why(&fs.PathError{Op: "open", Err: fs.ErrNotExist}) != FolderAway {
		t.Error("Why does not say the three plain cases")
	}
}

// A new key is read before it is used: what it is for, where it stands on
// the office's clock, or why it is none. Only on the computer that holds
// the office's key, and nothing changes.
func TestANewKeyIsReadWithoutChangingAnything(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)

	var kept []string

	admin.Secret = func(text string) { kept = append(kept, text) }

	before := admin.Status()
	longer := w.key(9, "2028-12-31")

	view, err := admin.ReadLicence("  " + longer + "\n")
	if err != nil || view.Company != "Example Office Ltd" || view.Seats != 9 || view.Until != "2028-12-31" || view.ID != "B-2027-0001" ||
		view.Test || view.Status.State != licence.Active || !view.Status.Works || view.End != licence.End(longer) {
		t.Fatalf("reading a key: %+v, %v", view, err)
	}

	// The key is kept out of everything the program writes.
	if len(kept) != 1 || kept[0] != licence.Clean(longer) {
		t.Errorf("the key was not put on the list of what is never written: %d", len(kept))
	}

	// One that is over says so, on the office's clock.
	over, err := admin.ReadLicence(w.key(5, "2027-01-31"))
	if err != nil || over.Status.State != licence.Ended || over.Status.Works {
		t.Errorf("reading a key that is over: %+v, %v", over, err)
	}

	for text, why := range map[string]string{
		"not a key":                     "bad_shape",
		longer[:len(longer)-4] + "AAAA": "bad_signature",
	} {
		_, err := admin.ReadLicence(text)
		if Why(err) != office.BadLicence || LicenceWhy(err) != why {
			t.Errorf("reading %q: %v (%s, %s)", text[:9], err, Why(err), LicenceWhy(err))
		}
	}

	if after := admin.Status(); after.Version != before.Version || after.Licence.ID != before.Licence.ID || after.Licence.Until != before.Licence.Until {
		t.Errorf("reading a key changed the office: %+v", after)
	}

	// Not for a seat that cannot use one, and not with no office.
	member := w.keeper()
	if _, err := member.ReadLicence(longer); Why(err) != NoOffice {
		t.Errorf("reading a key with no office: %v", err)
	}

	// A test licence of ours says that it is one, and one that runs for
	// longer than a test does is no key at all.
	trial := w.testKey(5, "2027-03-01", "2027-04-30")

	if view, err := admin.ReadLicence(trial); err != nil || !view.Test || view.Until != "2027-04-30" {
		t.Errorf("reading a test key: %+v, %v", view, err)
	}

	if _, err := admin.ReadLicence(w.testKey(5, "2027-01-01", "2027-12-31")); LicenceWhy(err) != licence.TestTooLong {
		t.Errorf("a test key for a year: %v", err)
	}

	if _, err := admin.SetLicence(w.testKey(5, "2027-01-01", "2027-12-31")); LicenceWhy(err) != licence.TestTooLong {
		t.Errorf("a test key for a year was taken as the office's licence: %v", err)
	}
}
