package seat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * The second review of 2.0.0: what was still lost or shed after the first
 * one's fixes.
 */

// whats are the words of a seat's log as the admin reads it, in order.
func whats(t *testing.T, admin *Keeper, seat string) ([]string, SeatLog) {
	t.Helper()

	logs := must[[]SeatLog](t)(admin.Logs(LogFilter{Seat: seat}))
	if len(logs) != 1 {
		t.Fatalf("the seat's log: %+v", logs)
	}

	var out []string
	for _, l := range logs[0].Lines {
		out = append(out, l.What)
	}

	return out, logs[0]
}

// Finding 1: leaving while the folder is away. What waited for the folder
// and the line "left" are kept and written when the folder answers, also
// after a restart.
func TestLeavingWhileTheFolderIsAwayIsStillSaid(t *testing.T) {
	for _, restart := range []bool{false, true} {
		name := "the same run"
		if restart {
			name = "a restart in between"
		}

		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			admin := w.started(5)
			pat := w.joined(admin, "Pat", office.Member, true)
			seat := pat.Status().MySeat

			deeds := &fakeDeeds{list: []Deed{{ID: 7, At: w.now.Add(-time.Hour), Tool: "read_file", Outcome: "done", Summary: "Before the office"}}}
			pat.SkipDeeds(deeds)

			if n, err := pat.FlushAudit(deeds); err != nil || n != 1 {
				t.Fatalf("the first line: %d, %v", n, err)
			}

			parked := w.folder + ".away"
			if err := os.Rename(w.folder, parked); err != nil {
				t.Fatal(err)
			}

			pat.Refresh()

			w.now = w.now.Add(time.Minute)
			deeds.list = append(deeds.list, Deed{ID: 8, At: w.now, Tool: "send_email", Outcome: "done", Summary: "Sends a message."})

			w.now = w.now.Add(time.Minute)
			pat.Note(audit.Setting, "privacy", "done", "Privacy was set to private")

			w.now = w.now.Add(time.Minute)
			deeds.list = append(deeds.list, Deed{ID: 9, At: w.now, Tool: "write_file", Outcome: "done", Summary: "Writes a file."})

			w.now = w.now.Add(time.Minute)

			if err := pat.LeaveWith(false, deeds); err != nil {
				t.Fatal(err)
			}

			// The person has left: no office, no rule, at once.
			if pat.Has() || pat.Applied() != nil || pat.Status().State != StateNone {
				t.Fatalf("still in the office after leaving: %+v", pat.Status())
			}

			if !pat.Owes() {
				t.Fatal("nothing is kept to be said when the folder answers")
			}

			if n := pat.SayOwed(); n != 0 {
				t.Errorf("%d lines written into a folder that is away", n)
			}

			if restart {
				pat = w.keeperAt(pat.Root)

				if pat.Has() || pat.Applied() != nil {
					t.Fatal("after a restart the seat that left is in an office again")
				}

				if !pat.Owes() {
					t.Fatal("what was to be said was lost by a restart")
				}
			}

			if err := os.Rename(parked, w.folder); err != nil {
				t.Fatal(err)
			}

			if n := pat.SayOwed(); n != 4 {
				t.Errorf("%d lines written when the folder answered, want 4", n)
			}

			got, log := whats(t, admin, seat)
			if strings.Join(got, ",") != "joined,send_email,privacy,write_file,left" || !log.Result.Intact {
				t.Errorf("the log of the seat that left: %v (%+v)", got, log.Result)
			}

			if pat.Owes() || pat.SayOwed() != 0 || len(w.markers[pat.Root].raw) != 0 {
				t.Errorf("still kept after it was said: %s", w.markers[pat.Root].raw)
			}

			if again, _ := whats(t, admin, seat); len(again) != 5 {
				t.Errorf("said twice: %v", again)
			}
		})
	}
}

// Finding 1: joining another office before the folder of the one that was
// left answers loses nothing and mixes nothing.
func TestLeavingAwayAndJoiningAnotherOfficeKeepsBoth(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	pat := w.joined(admin, "Pat", office.Member, true)
	seat := pat.Status().MySeat

	must[int](t)(pat.FlushAudit(nil))

	parked := w.folder + ".away"
	if err := os.Rename(w.folder, parked); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()
	pat.Note(audit.Setting, "privacy", "done", "Privacy was set to private")

	if err := pat.LeaveWith(false, nil); err != nil {
		t.Fatal(err)
	}

	// An office of Pat's own, in another folder.
	second := t.TempDir()

	st := must[Status](t)(pat.Start(second, "Second Office", w.key(5, "2027-12-31"), "Pat"))
	if st.State != StateAdmin || !pat.Owes() {
		t.Fatalf("after starting another office: %+v, owes %v", st, pat.Owes())
	}

	other := st.MySeat

	pat = w.keeperAt(pat.Root)

	if st := pat.Status(); st.State != StateAdmin || st.Office != "Second Office" || !pat.Owes() {
		t.Fatalf("after a restart: %+v, owes %v", st, pat.Owes())
	}

	if err := os.Rename(parked, w.folder); err != nil {
		t.Fatal(err)
	}

	must[int](t)(pat.FlushAudit(nil))

	if n := pat.SayOwed(); n != 2 {
		t.Errorf("%d lines written to the office that was left, want 2", n)
	}

	if got, log := whats(t, admin, seat); strings.Join(got, ",") != "joined,privacy,left" || !log.Result.Intact {
		t.Errorf("the log in the office that was left: %v (%+v)", got, log.Result)
	}

	// Nothing of the one in the other's folder.
	if names, _ := os.ReadDir(filepath.Join(second, "audit")); len(names) != 1 || names[0].Name() != other+".jsonl" {
		t.Errorf("the second office's logs: %v", names)
	}

	if names, _ := os.ReadDir(filepath.Join(w.folder, "audit")); len(names) != 1 || names[0].Name() != seat+".jsonl" {
		t.Errorf("the first office's logs: %v", names)
	}

	// The marker is the second office's alone: with its file gone the
	// second office's rules hold.
	if err := os.Remove(pat.Path); err != nil {
		t.Fatal(err)
	}

	if st := w.keeperAt(pat.Root).Status(); st.State != StateDamaged || st.Office != "Second Office" || !st.Applies {
		t.Errorf("the marker after what was owed was said: %+v", st)
	}
}

// open is a keeper on a brain that is NOT sealed (the default install),
// over the same folder and store.
func (w *world) open(root string) *Keeper {
	k := New(root, &sealed{on: false})
	k.Marker = w.marker(root)
	k.Now = func() time.Time { return w.now }
	k.Wait, k.LongWait = 5*time.Second, 5*time.Second

	return k
}

// Finding 2: on a brain that is not sealed, a well-formed state written
// over the office's file while the program is stopped sheds nothing.
func TestAWellFormedStateWrittenOverTheFileShedsNothing(t *testing.T) {
	_, fresh, err := office.NewKey()
	if err != nil {
		t.Fatal(err)
	}

	for name, forge := range map[string]func(real map[string]json.RawMessage, first json.RawMessage) map[string]any{
		// The reviewer's: her seat id, any keys, a folder that is nowhere.
		"other keys": func(real map[string]json.RawMessage, _ json.RawMessage) map[string]any {
			return map[string]any{"v": 1, "seat": real["seat"], "name": "Ann", "seat_key": office.PrivateText(fresh), "pinned": office.KeyOf(fresh), "folder": "/nowhere"}
		},
		// Her own keys, read from the plain file, and no manifest.
		"her keys, no manifest": func(real map[string]json.RawMessage, _ json.RawMessage) map[string]any {
			return map[string]any{"v": 1, "seat": real["seat"], "name": "Ann", "seat_key": real["seat_key"], "pinned": real["pinned"], "folder": real["folder"]}
		},
		// Her own keys and the office's first manifest, from before she
		// was taken in and before there were rules.
		"her keys, the first manifest": func(real map[string]json.RawMessage, first json.RawMessage) map[string]any {
			return map[string]any{"v": 1, "seat": real["seat"], "name": "Ann", "seat_key": real["seat_key"], "pinned": real["pinned"], "folder": real["folder"], "manifest": first, "version": 1}
		},
		// Her own keys and the right manifest, and a folder that is nowhere.
		"another folder": func(real map[string]json.RawMessage, _ json.RawMessage) map[string]any {
			return map[string]any{"v": 1, "seat": real["seat"], "name": "Ann", "seat_key": real["seat_key"], "pinned": real["pinned"], "folder": "/nowhere", "manifest": real["manifest"], "version": real["version"], "member": true}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			admin := w.started(5)

			first, err := os.ReadFile(filepath.Join(w.folder, office.ManifestFile))
			if err != nil {
				t.Fatal(err)
			}

			ann := w.joined(admin, "Ann", office.Member, false)

			must[Status](t)(admin.SetRules(office.Rules{
				Text: []office.RuleText{{ID: "t1", Text: "Offers are sent by Vera."}}, GroupsOff: []string{"browser"}, PrivateOnly: true, Audit: true,
			}))
			must[Status](t)(admin.SetApprovals([]office.Approval{{ID: "a1", Action: "send", Who: office.Who{Role: office.WhoAdmin}}}))
			ann.Refresh()

			raw, _, err := (&sealed{}).Read(ann.Path)
			if err != nil {
				t.Fatal(err)
			}

			var real map[string]json.RawMessage
			if err := json.Unmarshal(raw, &real); err != nil {
				t.Fatal(err)
			}

			forged, err := json.Marshal(forge(real, first))
			if err != nil {
				t.Fatal(err)
			}

			// The whole state as this program wrote it opens, plain.
			if err := os.WriteFile(ann.Path, raw, 0o600); err != nil {
				t.Fatal(err)
			}

			if st := w.open(ann.Root).Status(); st.State != StateMember || !st.Applies {
				t.Fatalf("the program's own plain state does not open: %+v", st)
			}

			if err := os.WriteFile(ann.Path, forged, 0o600); err != nil {
				t.Fatal(err)
			}

			again := w.open(ann.Root)
			again.Refresh()

			a := again.Applied()
			if a == nil || !a.Rules.PrivateOnly || len(a.Rules.GroupsOff) != 1 || len(again.Needs([]string{"send"})) != 1 {
				t.Fatalf("the office's rules were shed: %+v, state %+v", a, again.Status())
			}

			if st := again.Status(); st.State != StateDamaged || st.Why != FileDamaged || !st.Applies || st.Folder != w.folder {
				t.Errorf("what the page is told: %+v", st)
			}
		})
	}
}

// A seat the administrator removed is removed, also after a restart: the
// rule above does not hold it to rules of an office it is no longer in.
func TestARemovedSeatIsNotHeldToTheOldRules(t *testing.T) {
	w, admin, ann := ruled(t)

	must[Status](t)(admin.RemoveSeat(ann.Status().MySeat))
	ann.Refresh()

	for i, k := range []*Keeper{ann, w.keeperAt(ann.Root)} {
		if st := k.Status(); st.State != StateRemoved || st.Applies || k.Applied() != nil {
			t.Errorf("a removed seat (%d): %+v", i, st)
		}
	}

	if err := os.Remove(ann.Path); err != nil {
		t.Fatal(err)
	}

	if k := w.keeperAt(ann.Root); k.Has() || k.Applied() != nil {
		t.Errorf("a removed seat whose file is gone is held to the old rules: %+v", k.Status())
	}
}

// swapIn writes, with the office's own key, a manifest that gives seat to
// a new key, and returns the request that key made.
func swapIn(t *testing.T, w *world, admin *Keeper, seat, name string, accept bool) office.Join {
	t.Helper()

	_, theirs, err := office.NewKey()
	if err != nil {
		t.Fatal(err)
	}

	j := must[office.Join](t)(office.NewJoin(name, theirs, w.now))
	j.Seat, j.Sig = seat, ""

	raw, _ := json.Marshal(j)
	j.Sig = must[string](t)(office.Sign(theirs, office.PurposeJoin, raw))

	if !accept {
		return j
	}

	admin.mu.Lock()
	key, _ := office.PrivateFromText(admin.st.AdminKey)
	base := *admin.manifest
	admin.mu.Unlock()

	if _, in := base.SeatByID(seat); in {
		base = must[office.Manifest](t)(base.Remove(seat, w.now))
	}

	next := must[office.Manifest](t)(acceptAnyway(base, j, w))
	next = must[office.Manifest](t)(office.Seal(next, key))

	if err := office.WriteManifest(w.folder, next); err != nil {
		t.Fatal(err)
	}

	return j
}

// Finding 4: the id of a seat that was removed is not given out again.
func TestTheIDOfARemovedSeatIsNotAcceptedAgain(t *testing.T) {
	w, admin, ann := ruled(t)
	seat := ann.Status().MySeat

	must[Status](t)(admin.RemoveSeat(seat))

	j := swapIn(t, w, admin, seat, "Ann", false)
	if err := office.WriteJoin(w.folder, j); err != nil {
		t.Fatal(err)
	}

	st, err := admin.Accept(seat, w.shownKey(admin, seat), office.Member, false)
	if Why(err) != SeatFormer {
		t.Fatalf("a removed seat's id was accepted again: %v", err)
	}

	if len(st.Roster) != 1 {
		t.Errorf("the roster after the refusal: %+v", st.Roster)
	}
}

// Finding 4: a member whose id the office gives to another key is held,
// and what it believed before goes on applying (as with every hold).
func TestAMemberWhoseSeatWentToAnotherKeyKeepsTheRules(t *testing.T) {
	w, admin, ann := ruled(t)

	swapIn(t, w, admin, ann.Status().MySeat, "Ann", true)
	ann.Refresh()

	for i, k := range []*Keeper{ann, w.keeperAt(ann.Root)} {
		if i == 1 {
			k.Refresh()
		}

		st := k.Status()
		if st.Held != office.HeldSeatKey || !st.Applies {
			t.Errorf("(%d) held %q, applies %v", i, st.Held, st.Applies)
		}

		if a := k.Applied(); a == nil || !a.Rules.PrivateOnly || len(k.Needs([]string{"send"})) != 1 {
			t.Errorf("(%d) the rules it believed were shed: %+v", i, a)
		}

		// Nothing new is taken, and nothing is signed into the folder.
		if _, _, err := k.Library(); Why(err) != OfficeHeld || HeldWhy(err) != office.HeldSeatKey {
			t.Errorf("(%d) the library: %v", i, err)
		}

		k.Note(audit.Setting, "privacy", "done", "a setting")

		if n, err := k.FlushAudit(nil); n != 0 || err != nil {
			t.Errorf("(%d) %d lines written under a seat somebody else holds (%v)", i, n, err)
		}
	}
}

// Finding 5: the file deleted and the clock forward. The last line the
// docs promise is written from what the store remembers.
func TestWithTheFileGoneAnEndByTheClockIsStillSaid(t *testing.T) {
	w, admin, ann := ruled(t)
	seat := ann.Status().MySeat

	must[int](t)(ann.FlushAudit(nil))

	if err := os.Remove(ann.Path); err != nil {
		t.Fatal(err)
	}

	again := w.keeperAt(ann.Root)
	again.Now = func() time.Time { return w.now.AddDate(2, 0, 0) }

	if again.Applied() != nil {
		t.Fatal("the design: an office whose licence is over stops")
	}

	for i := 0; i < 3; i++ {
		again.SayOwed()
	}

	got, log := whats(t, admin, seat)
	if len(got) == 0 || got[len(got)-1] != "ended" || !log.Result.Intact {
		t.Fatalf("the log: %v (%+v)", got, log.Result)
	}

	if n := strings.Count(strings.Join(got, ","), "ended"); n != 1 {
		t.Errorf("%d lines say the office ended, want one", n)
	}

	if last := log.Lines[len(log.Lines)-1]; !strings.Contains(last.Summary, "2029-03-10") {
		t.Errorf("the line does not say by which day of its clock: %q", last.Summary)
	}

	// After a restart it is not said again; with the clock right again the
	// rules hold as before.
	later := w.keeperAt(ann.Root)
	later.Now = again.Now
	later.SayOwed()

	if got, _ := whats(t, admin, seat); strings.Count(strings.Join(got, ","), "ended") != 1 {
		t.Errorf("said again after a restart: %v", got)
	}

	if a := w.keeperAt(ann.Root).Applied(); a == nil || !a.Rules.PrivateOnly {
		t.Errorf("with the clock right again: %+v", a)
	}
}

// Finding 8: the office folder became a link to somewhere else after it
// was chosen. It is away, and nothing is read or written through it.
func TestAFolderThatBecameALinkIsAwayAndNeverFollowed(t *testing.T) {
	w, admin, ann := ruled(t)

	moved := w.folder + ".moved"
	if err := os.Rename(w.folder, moved); err != nil {
		t.Fatal(err)
	}

	decoy := t.TempDir()

	// A link to the office itself, moved, is the one way that is taken
	// since the third review (TestAShareThatComesBackAtAnotherPlaceIsTakenUp);
	// a link to anything else is what this test holds.
	for what, target := range map[string]string{"an empty folder": decoy} {
		if err := os.Symlink(target, w.folder); err != nil {
			t.Skip("no links here")
		}

		ann.Note(audit.Setting, "privacy", "done", "a setting")
		ann.Refresh()

		if st := ann.Status(); st.Reach != "away" || st.AwayWhy != FolderMoved || !st.Applies {
			t.Errorf("%s: reach %q, why %q, applies %v", what, st.Reach, st.AwayWhy, st.Applies)
		}

		if n, err := ann.FlushAudit(nil); n != 0 {
			t.Errorf("%s: %d lines written through the link (%v)", what, n, err)
		}

		before, _ := os.ReadFile(filepath.Join(moved, office.ManifestFile))

		if _, err := admin.Rename("Through A Link"); Why(err) != FolderMoved {
			t.Errorf("%s: a change of the office through the link: %v", what, err)
		}

		if _, err := admin.Publish(library.Skill, "x.md", []byte("x")); Why(err) != FolderMoved {
			t.Errorf("%s: a publication through the link: %v", what, err)
		}

		if _, _, err := admin.Joiners(); Why(err) != FolderMoved {
			t.Errorf("%s: reading through the link: %v", what, err)
		}

		if after, _ := os.ReadFile(filepath.Join(moved, office.ManifestFile)); string(after) != string(before) {
			t.Errorf("%s: the office was changed through the link", what)
		}

		if names, _ := os.ReadDir(decoy); len(names) != 0 {
			t.Errorf("%s: written into the link's target: %v", what, names)
		}

		if err := os.Remove(w.folder); err != nil {
			t.Fatal(err)
		}
	}

	// After a restart the same: the real place is kept with the state.
	if err := os.Symlink(decoy, w.folder); err != nil {
		t.Fatal(err)
	}

	again := w.keeperAt(ann.Root)
	again.Refresh()

	if st := again.Status(); st.Reach != "away" || st.AwayWhy != FolderMoved {
		t.Errorf("after a restart: reach %q, why %q", st.Reach, st.AwayWhy)
	}

	if err := os.Remove(w.folder); err != nil {
		t.Fatal(err)
	}

	// Back where it was: reachable again.
	if err := os.Rename(moved, w.folder); err != nil {
		t.Fatal(err)
	}

	ann.Refresh()

	if st := ann.Status(); st.Reach != "reachable" {
		t.Errorf("back where it was: reach %q (%q)", st.Reach, st.AwayWhy)
	}

	if n, err := ann.FlushAudit(nil); n == 0 || err != nil {
		t.Errorf("back where it was the log is not written: %d, %v", n, err)
	}
}

// An office chosen through a link stays reachable: that link the person
// chose, and where it led then is where it must lead.
func TestAnOfficeChosenThroughALinkStaysReachable(t *testing.T) {
	w := newWorld(t)

	through := filepath.Join(t.TempDir(), "share")
	if err := os.Symlink(w.folder, through); err != nil {
		t.Skip("no links here")
	}

	admin := w.keeper()
	must[Status](t)(admin.Start(through, "Example Office", w.key(5, "2027-12-31"), "Vera"))
	admin.Refresh()

	if st := admin.Status(); st.Reach != "reachable" || st.State != StateAdmin {
		t.Fatalf("reach %q (%q)", st.Reach, st.AwayWhy)
	}

	must[Status](t)(admin.Rename("Example Bureau"))

	// The link now leads elsewhere.
	if err := os.Remove(through); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(t.TempDir(), through); err != nil {
		t.Fatal(err)
	}

	if _, err := admin.Rename("Elsewhere"); Why(err) != FolderMoved {
		t.Errorf("a change through a link that leads elsewhere now: %v", err)
	}
}

// Finding 9: a publication that landed after "away" was said is taken up:
// remembered, and written in the publisher's log.
func TestAPublicationThatLandsLateIsRememberedAndLogged(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	pat := w.joined(admin, "Pat", office.Member, true)
	seat := pat.Status().MySeat

	must[int](t)(pat.FlushAudit(nil))

	var pieces atomic.Int64

	slowPieces(pat, 150*time.Millisecond, &pieces)
	pat.LongWait = 20 * time.Millisecond

	if _, err := pat.Publish(library.Skill, "late.md", []byte("how to be late")); Why(err) != FolderAway {
		t.Fatalf("a publication given up on: %v", err)
	}

	for end := time.Now().Add(10 * time.Second); pat.Carrying() != nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the file never arrived")
		}
	}

	pat.inPiece.Store(nil)
	pat.LongWait = 5 * time.Second

	pat.mu.Lock()
	known := len(pat.st.Shelf)
	pat.mu.Unlock()

	if known != 1 {
		t.Errorf("the entry that landed late is not remembered (%d known)", known)
	}

	must[int](t)(pat.FlushAudit(nil))

	if got, _ := whats(t, admin, seat); strings.Join(got, ",") != "joined,published" {
		t.Errorf("the publisher's log: %v", got)
	}

	if items, _, err := admin.Library(); err != nil || len(items) != 1 || items[0].Name != "late.md" {
		t.Errorf("the library: %+v, %v", items, err)
	}
}

// Finding 10: an approver's yes or no is a line of the kind "decision" in
// the approver's own log: the request's number and whose it is, yes or
// no, and no word of the card.
func TestAnApproversDecisionIsALineOfItsOwnKind(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	pat := w.joined(admin, "Pat", office.Member, false)
	ann := w.joined(admin, "Ann", office.Approver, false)

	must[Status](t)(admin.SetApprovals([]office.Approval{{ID: "a1", Action: "send", Who: office.Who{Role: office.WhoApprovers}}}))
	pat.Refresh()
	ann.Refresh()

	const secret = "the offer of 4 200 to Rila Ltd"

	one := must[Held](t)(pat.Hold(41, pat.Needs([]string{"send"}), "send_email", "Send "+secret))
	two := must[Held](t)(pat.Hold(42, pat.Needs([]string{"send"}), "send_email", "Send again "+secret))
	pat.Settle()

	must[int](t)(ann.FlushAudit(nil))

	if _, err := ann.DecideRequest(one.Request.ID, true, "Fine, "+secret); err != nil {
		t.Fatal(err)
	}

	if _, err := ann.DecideRequest(two.Request.ID, false, ""); err != nil {
		t.Fatal(err)
	}

	must[int](t)(ann.FlushAudit(nil))

	_, log := whats(t, admin, ann.Status().MySeat)

	var got []string

	for _, l := range log.Lines {
		if l.Kind == audit.Decision {
			got = append(got, l.What+" "+l.Outcome+" "+l.Summary)
		}

		if strings.Contains(l.Summary+l.What+l.Outcome, "4 200") || strings.Contains(l.Summary, "Rila") {
			t.Errorf("a line carries the card's or the note's words: %+v", l)
		}
	}

	want := "approved done Request " + one.Request.ID + " of Pat|refused done Request " + two.Request.ID + " of Pat"
	if strings.Join(got, "|") != want {
		t.Errorf("the decisions in the approver's log:\n got %q\nwant %q", strings.Join(got, "|"), want)
	}
}
