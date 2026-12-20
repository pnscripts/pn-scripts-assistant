package seat

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * The third review of 2.0.0: a share that comes back at another place, a
 * removal that lands late, and lines that are dropped.
 */

// linked is an office started and joined through a link "share" that
// leads to the world's folder, with a log, Ann as a member.
func linked(t *testing.T) (w *world, share string, admin, ann *Keeper) {
	t.Helper()

	w = newWorld(t)

	share = filepath.Join(t.TempDir(), "share")
	if err := os.Symlink(w.folder, share); err != nil {
		t.Skip("no links here")
	}

	admin = w.keeper()
	must[Status](t)(admin.Start(share, "Example Office", w.key(5, "2027-12-31"), "Vera"))
	must[Status](t)(admin.SetRules(office.Rules{Audit: true}))

	ann = w.keeper()

	seen := must[Seen](t)(ann.Look(share))
	st := must[Status](t)(ann.Join(share, "Ann", seen.Fingerprint))
	must[Status](t)(admin.Accept(st.MySeat, w.shownKey(admin, st.MySeat), office.Member, false))
	ann.Refresh()

	if st := ann.Status(); st.State != StateMember || st.Reach != "reachable" {
		t.Fatalf("Ann after joining: %+v", st)
	}

	return w, share, admin, ann
}

// point makes the link lead to target.
func point(t *testing.T, link, target string) {
	t.Helper()

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// copyDir copies the plain files of a folder tree.
func copyDir(t *testing.T, from, to string) {
	t.Helper()

	err := filepath.Walk(from, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(from, path)
		dst := filepath.Join(to, rel)

		if info.IsDir() {
			return os.MkdirAll(dst, 0o700)
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		return os.WriteFile(dst, raw, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Finding 1: the share comes back at another place (mounted again under
// another name) and the link is pointed at it. The same office is there,
// signed by its key, no older than what was believed: it is taken up, the
// new place is remembered, and one line says the folder moved.
func TestAShareThatComesBackAtAnotherPlaceIsTakenUp(t *testing.T) {
	w, share, admin, ann := linked(t)
	seat := ann.Status().MySeat

	mnt2 := filepath.Join(t.TempDir(), "mnt2")
	if err := os.Rename(w.folder, mnt2); err != nil {
		t.Fatal(err)
	}

	point(t, share, mnt2)

	for name, k := range map[string]*Keeper{"admin": admin, "member": ann} {
		k.Refresh()

		if st := k.Status(); st.Reach != "reachable" || !st.Applies {
			t.Errorf("%s: reach %q, why %q, applies %v", name, st.Reach, st.AwayWhy, st.Applies)
		}
	}

	must[Status](t)(admin.Rename("Example Bureau"))

	if m := must[office.Manifest](t)(office.ReadManifest(mnt2)); m.Name != "Example Bureau" {
		t.Errorf("the change did not reach the folder at its new place: %q", m.Name)
	}

	if n, err := ann.FlushAudit(nil); n == 0 || err != nil {
		t.Errorf("the member's log at the new place: %d, %v", n, err)
	}

	got, _ := whats(t, admin, seat)
	if n := strings.Count(strings.Join(got, ","), "folder moved"); n != 1 {
		t.Errorf("%d lines say the folder moved, want one: %v", n, got)
	}

	// Remembered: after a restart the new place is the place, and a look
	// again says nothing more.
	again := w.keeperAt(ann.Root)
	again.Refresh()

	if st := again.Status(); st.Reach != "reachable" {
		t.Errorf("after a restart: reach %q, why %q", st.Reach, st.AwayWhy)
	}

	again.mu.Lock()
	real := again.st.Real
	again.mu.Unlock()

	if want, _ := filepath.EvalSymlinks(mnt2); real != want {
		t.Errorf("the place kept is %q, want %q", real, want)
	}

	must[int](t)(again.FlushAudit(nil))

	if got, _ := whats(t, admin, seat); strings.Count(strings.Join(got, ","), "folder moved") != 1 {
		t.Errorf("said again after a restart: %v", got)
	}
}

// Finding 1, the other side: a link that leads to anything but the same
// office, no older than believed, stays FolderMoved.
func TestALinkToAnythingButTheSameOfficeStaysMoved(t *testing.T) {
	w, share, admin, ann := linked(t)

	// A copy of the office as it was, then a change: the copy is older.
	older := filepath.Join(t.TempDir(), "older")
	copyDir(t, w.folder, older)
	must[Status](t)(admin.Rename("Example Bureau"))
	ann.Refresh()

	// Another office, under another key.
	other := newWorldIn(t, w)
	other.started(3)

	// The same office, copied into the member's own brain folder.
	inside := filepath.Join(ann.Root, "office-copy")
	copyDir(t, w.folder, inside)

	// For the admin that is another assistant's folder, which the program
	// around this package protects (Protected).
	annRoot, _ := filepath.EvalSymlinks(ann.Root)
	admin.Protected = func(real string) bool {
		return real == annRoot || strings.HasPrefix(real, annRoot+string(filepath.Separator))
	}

	for name, target := range map[string]string{
		"an empty folder":          t.TempDir(),
		"an older copy":            older,
		"another office":           other.folder,
		"a copy inside the brain":  inside,
		"a folder that is not one": filepath.Join(t.TempDir(), "nothing"),
	} {
		point(t, share, target)

		for who, k := range map[string]*Keeper{"admin": admin, "member": ann} {
			k.Refresh()

			if st := k.Status(); st.Reach != "away" || (st.AwayWhy != FolderMoved && st.AwayWhy != FolderAway) {
				t.Errorf("%s, %s: reach %q, why %q", name, who, st.Reach, st.AwayWhy)
			}

			kept := k.placeNow(share)

			if want, _ := filepath.EvalSymlinks(w.folder); kept != want {
				t.Errorf("%s, %s: the place kept became %q", name, who, kept)
			}
		}

		if _, err := admin.Rename("Through A Link"); Why(err) != FolderMoved && Why(err) != FolderAway {
			t.Errorf("%s: a change through the link: %v", name, err)
		}
	}

	if m := must[office.Manifest](t)(office.ReadManifest(older)); m.Name != "Example Office" {
		t.Errorf("the older copy was written: %q", m.Name)
	}

	// Back at the real place: reachable again.
	point(t, share, w.folder)
	ann.Refresh()

	if st := ann.Status(); st.Reach != "reachable" {
		t.Errorf("back at its place: reach %q (%q)", st.Reach, st.AwayWhy)
	}
}

// Review pass 4, finding 1: a plain copy of the office as it is now (a
// restored backup, a snapshot, a copy somebody made) holds the same office,
// signed, of the same version. Its content says nothing of which folder it
// is, so it is never followed: a removal made on the administrator's
// computer must not land in the copy while the real folder still lists the
// person, and a member's lines must not be written into it.
func TestACurrentCopyOfTheOfficeIsNotFollowed(t *testing.T) {
	w, share, admin, ann := linked(t)
	seat := ann.Status().MySeat

	copied := filepath.Join(t.TempDir(), "copy")
	copyDir(t, w.folder, copied)

	point(t, share, copied)

	for who, k := range map[string]*Keeper{"admin": admin, "member": ann} {
		k.Refresh()

		if st := k.Status(); st.Reach != "away" || st.AwayWhy != FolderMoved {
			t.Errorf("%s: a current copy: reach %q, why %q", who, st.Reach, st.AwayWhy)
		}

		if kept, want := k.placeNow(share), must[string](t)(filepath.EvalSymlinks(w.folder)); kept != want {
			t.Errorf("%s: the place kept became %q", who, kept)
		}
	}

	if _, err := admin.RemoveSeat(seat); Why(err) != FolderMoved {
		t.Errorf("a removal through the link to a copy: %v", err)
	}

	if n, _ := ann.FlushAudit(nil); n != 0 {
		t.Errorf("the member wrote %d lines into the copy", n)
	}

	for name, at := range map[string]string{"the real folder": w.folder, "the copy": copied} {
		m := must[office.Manifest](t)(office.ReadManifest(at))
		if _, in := m.SeatByID(seat); !in {
			t.Errorf("%s no longer lists Ann", name)
		}
	}

	// Back at the real place: nothing is stuck, and the removal lands there.
	point(t, share, w.folder)

	for who, k := range map[string]*Keeper{"admin": admin, "member": ann} {
		k.Refresh()

		if st := k.Status(); st.Reach != "reachable" {
			t.Errorf("%s back at its place: reach %q (%q)", who, st.Reach, st.AwayWhy)
		}
	}

	must[Status](t)(admin.RemoveSeat(seat))

	if m := must[office.Manifest](t)(office.ReadManifest(w.folder)); func() bool { _, in := m.SeatByID(seat); return in }() {
		t.Error("the real folder still lists Ann after the removal")
	}
}

// Review pass 4, finding 1: what 2.0.0 kept does not say which folder the
// office was in. It learns that at the next look that finds the folder at
// its own place; until then a folder at another place is not followed.
func TestWhatTwoZeroKeptLearnsWhichFolderItIs(t *testing.T) {
	w, share, admin, _ := linked(t)

	forget := func() {
		admin.mu.Lock()
		admin.st.RealID = ""
		must[struct{}](t)(struct{}{}, admin.save())
		admin.mu.Unlock()
	}

	// Moved before it learned: not followed.
	forget()
	again := w.keeperAt(admin.Root)

	mnt2 := filepath.Join(t.TempDir(), "mnt2")
	if err := os.Rename(w.folder, mnt2); err != nil {
		t.Fatal(err)
	}

	point(t, share, mnt2)
	again.Refresh()

	if st := again.Status(); st.Reach != "away" || st.AwayWhy != FolderMoved {
		t.Errorf("not known which folder it was: reach %q, why %q", st.Reach, st.AwayWhy)
	}

	// Back at its place it learns, and a move after that is followed.
	if err := os.Rename(mnt2, w.folder); err != nil {
		t.Fatal(err)
	}

	point(t, share, w.folder)
	again.Refresh()

	again.mu.Lock()
	id := again.st.RealID
	again.mu.Unlock()

	if want := folderID(must[string](t)(filepath.EvalSymlinks(w.folder))); id == "" || id != want {
		t.Fatalf("learned %q, want %q", id, want)
	}

	if err := os.Rename(w.folder, mnt2); err != nil {
		t.Fatal(err)
	}

	point(t, share, mnt2)

	later := w.keeperAt(admin.Root)
	later.Refresh()

	if st := later.Status(); st.Reach != "reachable" {
		t.Errorf("after learning, a rename: reach %q, why %q", st.Reach, st.AwayWhy)
	}
}

// Finding 1: a member who left while the share was away pays what it owes
// when the share comes back at another place.
func TestWhatIsOwedFollowsAShareThatCameBackElsewhere(t *testing.T) {
	w, share, admin, ann := linked(t)
	seat := ann.Status().MySeat

	must[int](t)(ann.FlushAudit(nil))

	mnt2 := filepath.Join(t.TempDir(), "mnt2")
	if err := os.Rename(w.folder, mnt2); err != nil {
		t.Fatal(err)
	}

	ann.Refresh()

	if err := ann.Leave(false); err != nil {
		t.Fatal(err)
	}

	if !ann.Owes() {
		t.Fatal("nothing owed after leaving while away")
	}

	point(t, share, mnt2)

	if n := ann.SayOwed(); n != 1 {
		t.Errorf("%d lines written at the new place, want the one \"left\"", n)
	}

	admin.Refresh()

	if got, _ := whats(t, admin, seat); len(got) == 0 || got[len(got)-1] != "left" {
		t.Errorf("the log of the seat that left: %v", got)
	}
}

// Finding 2: a removal that lands after the admin was told "away" is
// remembered all the same: the removed seat's id is not accepted again.
func TestARemovalThatLandsLateIsRememberedAsFormer(t *testing.T) {
	w, admin, ann := ruled(t)
	seat := ann.Status().MySeat

	slowSteps(admin, 60*time.Millisecond)
	admin.Wait = 10 * time.Millisecond

	if _, err := admin.RemoveSeat(seat); Why(err) != FolderAway {
		t.Fatalf("a removal given up on: %v", err)
	}

	idle(t, admin)
	admin.inStep.Store(nil)
	admin.Wait = 5 * time.Second

	if st := admin.Status(); len(st.Roster) != 1 {
		t.Fatalf("the late removal is not believed: %+v", st.Roster)
	}

	j := swapIn(t, w, admin, seat, "Ann", false)
	if err := office.WriteJoin(w.folder, j); err != nil {
		t.Fatal(err)
	}

	if _, err := admin.Accept(seat, w.shownKey(admin, seat), office.Member, false); Why(err) != SeatFormer {
		t.Errorf("the id of a seat removed late was accepted again: %v", err)
	}

	logs := must[[]SeatLog](t)(admin.Logs(LogFilter{Seat: seat}))
	if len(logs) != 1 || !logs[0].Former {
		t.Errorf("the removed seat's log is not listed as a former seat's: %+v", logs)
	}

	// Removed once, remembered once.
	admin.mu.Lock()
	n := 0
	for _, f := range admin.st.Former {
		if f.Seat == seat {
			n++
		}
	}
	admin.mu.Unlock()

	if n != 1 {
		t.Errorf("the removed seat is remembered %d times", n)
	}
}

// Finding 3: lines owed for longer than OwedFor are not dropped silently:
// one line says how many were not kept, written when the folder answers.
func TestOwedLinesTooOldForTheFolderAreCountedNotDropped(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	must[Status](t)(admin.SetRules(office.Rules{Audit: true}))
	pat := w.joined(admin, "Pat", office.Member, true)
	seat := pat.Status().MySeat

	deeds := &fakeDeeds{}
	pat.SkipDeeds(deeds)
	must[int](t)(pat.FlushAudit(deeds))

	parked := w.folder + ".away"
	if err := os.Rename(w.folder, parked); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()

	for i := 0; i < 3; i++ {
		w.now = w.now.Add(time.Minute)
		deeds.list = append(deeds.list, Deed{ID: int64(10 + i), At: w.now, Tool: "write_file", Outcome: "done", Summary: "Writes a file."})
	}

	if err := pat.LeaveWith(false, deeds); err != nil {
		t.Fatal(err)
	}

	w.now = w.now.Add(OwedFor + 24*time.Hour)
	pat.SayOwed()

	if err := os.Rename(parked, w.folder); err != nil {
		t.Fatal(err)
	}

	pat.SayOwed()

	got, log := whats(t, admin, seat)
	if strings.Join(got, ",") != "joined,not kept,left" || !log.Result.Intact {
		t.Fatalf("the log: %v (%+v)", got, log.Result)
	}

	if line := log.Lines[1].Summary; !strings.HasPrefix(line, "3 lines were not kept") {
		t.Errorf("the line in their place: %q", line)
	}

	if pat.Owes() {
		t.Error("still owed after it was said")
	}
}

// Finding 3: more deeds than MostWaiting at leaving: the rest are counted
// in one line, not dropped silently.
func TestMoreDeedsThanKeptAtLeavingAreCounted(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	must[Status](t)(admin.SetRules(office.Rules{Audit: true}))
	pat := w.joined(admin, "Pat", office.Member, true)
	seat := pat.Status().MySeat

	deeds := &fakeDeeds{}
	pat.SkipDeeds(deeds)
	must[int](t)(pat.FlushAudit(deeds))

	parked := w.folder + ".away"
	if err := os.Rename(w.folder, parked); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()

	const extra = 300

	for i := 0; i < MostWaiting+extra; i++ {
		deeds.list = append(deeds.list, Deed{ID: int64(100 + i), At: w.now.Add(time.Duration(i) * time.Millisecond), Tool: "read_file", Outcome: "done", Summary: "Reads a file."})
	}

	w.now = w.now.Add(time.Hour)

	if err := pat.LeaveWith(false, deeds); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(parked, w.folder); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 40 && pat.Owes(); i++ {
		pat.SayOwed()
	}

	got, log := whats(t, admin, seat)
	if len(got) != 1+MostWaiting+2 || got[len(got)-1] != "left" || got[len(got)-2] != "not kept" || !log.Result.Intact {
		t.Fatalf("%d lines, the last %v (%+v)", len(got), got[max(0, len(got)-3):], log.Result)
	}

	if line := log.Lines[len(log.Lines)-2].Summary; !strings.HasPrefix(line, fmt.Sprintf("%d lines were not kept", extra)) {
		t.Errorf("the line in their place: %q", line)
	}

	_ = audit.Office
}
