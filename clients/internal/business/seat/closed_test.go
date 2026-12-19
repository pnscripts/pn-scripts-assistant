package seat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * The review's findings 2, 3 and 4: what somebody gets by deleting or
 * cutting a file, on their own computer or in the office folder.
 */

// ruled is an office with a private-only rule, a group of tools switched
// off and a rule that sending needs the admin, and Ann as a member.
func ruled(t *testing.T) (*world, *Keeper, *Keeper) {
	t.Helper()

	w := newWorld(t)
	admin := w.started(5)
	ann := w.joined(admin, "Ann", office.Member, false)

	must[Status](t)(admin.SetRules(office.Rules{
		Text: []office.RuleText{{ID: "t1", Text: "Offers are sent by Vera."}}, GroupsOff: []string{"browser"}, PrivateOnly: true, Audit: true,
	}))
	must[Status](t)(admin.SetApprovals([]office.Approval{{ID: "a1", Action: "send", Who: office.Who{Role: office.WhoAdmin}}}))

	ann.Refresh()

	if a := ann.Applied(); a == nil || !a.Rules.PrivateOnly || len(ann.Needs([]string{"send"})) != 1 {
		t.Fatalf("the rules do not apply before: %+v", a)
	}

	return w, admin, ann
}

// Finding 2a: the office's file deleted, cut or written over while the
// program is stopped sheds nothing.
func TestDeletingTheOfficesFileShedsNothing(t *testing.T) {
	for name, spoil := range map[string]func(path string) error{
		"deleted": os.Remove,
		"cut":     func(path string) error { return os.Truncate(path, 20) },
		"plain":   func(path string) error { return os.WriteFile(path, []byte(`{"v":1}`), 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			w, admin, ann := ruled(t)

			if _, err := ann.FlushAudit(nil); err != nil {
				t.Fatal(err)
			}

			if err := spoil(ann.Path); err != nil {
				t.Fatal(err)
			}

			again := w.keeperAt(ann.Root)

			if !again.Has() {
				t.Fatal("a brain that is a seat of an office says it is in none")
			}

			a := again.Applied()
			if a == nil || !a.Rules.PrivateOnly || len(a.Rules.GroupsOff) != 1 || len(a.Rules.Text) != 1 {
				t.Fatalf("the office's rules no longer apply: %+v", a)
			}

			waits := again.Needs([]string{"send"})
			if len(waits) != 1 {
				t.Fatalf("sending no longer waits for anybody: %+v", waits)
			}

			// It waits, and cannot be sent for approval until the state
			// is whole: nothing here can sign.
			if _, err := again.Hold(7, waits, "send_email", "Send to x"); err == nil {
				t.Error("a request was made by a seat with no state")
			}

			st := again.Status()
			if st.State != StateDamaged || !st.Applies || st.Office != "Example Office" || st.Folder != w.folder || !st.Rules.PrivateOnly {
				t.Errorf("what the page is told: %+v", st)
			}

			wantWhy := map[string]string{"deleted": FileMissing, "cut": FileDamaged, "plain": FilePlain}[name]
			if st.Why != wantWhy {
				t.Errorf("why: %q, want %q", st.Why, wantWhy)
			}

			// Leaving is said out loud: the admin reads it in the log.
			if err := again.Leave(false); err != nil {
				t.Fatal(err)
			}

			if again.Has() || again.Applied() != nil || w.keeperAt(ann.Root).Has() {
				t.Error("still in the office after leaving it")
			}

			logs := must[[]SeatLog](t)(admin.Logs(LogFilter{Seat: st.MySeat}))
			if len(logs) != 1 || len(logs[0].Lines) == 0 {
				t.Fatalf("the seat's log: %+v", logs)
			}

			if last := logs[0].Lines[len(logs[0].Lines)-1]; last.What != "left" || !logs[0].Result.Intact {
				t.Errorf("the last line of a seat that left: %+v (%+v)", last, logs[0].Result)
			}
		})
	}
}

// A state written before the store kept a marker is read as it was, and
// the marker is made from it.
func TestAStateFromBeforeTheMarkerStillOpens(t *testing.T) {
	w, _, ann := ruled(t)

	// What the tree before wrote: the state's file, and nothing in the
	// store; none of the fields this version added.
	w.markers[ann.Root].raw = nil

	raw, _, err := (&sealed{on: true}).Read(ann.Path)
	if err != nil {
		t.Fatal(err)
	}

	old := oldState(t, raw)

	if err := (&sealed{on: true}).Write(ann.Path, old); err != nil {
		t.Fatal(err)
	}

	again := w.keeperAt(ann.Root)

	if st := again.Status(); st.State != StateMember || !st.Applies || !st.Rules.PrivateOnly {
		t.Fatalf("an older state: %+v", st)
	}

	if len(w.markers[ann.Root].raw) == 0 {
		t.Error("no marker was made from an older state")
	}

	again.Note(audit.Setting, "privacy", "done", "a setting")

	if n, err := again.FlushAudit(nil); err != nil || n == 0 {
		t.Errorf("an older state writes its log: %d, %v", n, err)
	}
}

// Finding 2b: the licence over by this computer's clock alone. The seat
// says so in its log once, where the admin reads it.
func TestASeatThatEndedByItsOwnClockSaysSo(t *testing.T) {
	w, admin, ann := ruled(t)

	if _, err := ann.FlushAudit(nil); err != nil {
		t.Fatal(err)
	}

	ann.Now = func() time.Time { return w.now.AddDate(2, 0, 0) }

	if ann.Applied() != nil {
		t.Fatal("the design: an office whose licence is over stops")
	}

	for i := 0; i < 3; i++ {
		if _, err := ann.FlushAudit(nil); err != nil {
			t.Fatal(err)
		}
	}

	logs := must[[]SeatLog](t)(admin.Logs(LogFilter{Seat: ann.Status().MySeat}))
	if len(logs) != 1 || !logs[0].Result.Intact {
		t.Fatalf("the log: %+v", logs)
	}

	ended := 0

	for _, l := range logs[0].Lines {
		if l.What == "ended" {
			ended++

			if !strings.Contains(l.Summary, "2029-03-10") {
				t.Errorf("the line does not say by which day of its clock: %q", l.Summary)
			}
		}
	}

	if ended != 1 {
		t.Errorf("%d lines say the office ended on this seat, want one", ended)
	}

	// The admin sees when each seat last wrote.
	if logs[0].Last.IsZero() {
		t.Error("the admin is not told when the seat last wrote")
	}
}

// Finding 3: the end of a seat's log cut off, or the whole log removed,
// by anybody who writes to the folder.
func TestALogCutByAnybodyIsSeen(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	ann := w.joined(admin, "Ann", office.Member, false)
	seat := ann.Status().MySeat

	for i := 0; i < 5; i++ {
		ann.Note(audit.Setting, "privacy", "done", "line "+string(rune('a'+i)))
	}

	if n, err := ann.FlushAudit(nil); err != nil || n != 6 {
		t.Fatal(n, err)
	}

	read := func() SeatLog {
		t.Helper()

		logs := must[[]SeatLog](t)(admin.Logs(LogFilter{Seat: seat}))
		if len(logs) != 1 {
			t.Fatalf("%+v", logs)
		}

		return logs[0]
	}

	if log := read(); !log.Result.Intact || log.Result.Lines != 6 {
		t.Fatalf("before: %+v", log.Result)
	}

	path := filepath.Join(w.folder, "audit", seat+".jsonl")
	raw, _ := os.ReadFile(path)
	lines := strings.SplitAfter(string(raw), "\n")

	// A colleague with an editor takes the last three lines off.
	if err := os.WriteFile(path, []byte(strings.Join(lines[:3], "")), 0o644); err != nil {
		t.Fatal(err)
	}

	// The admin had seen six: three is shorter than it was.
	if log := read(); log.Result.Intact || log.Result.Why != audit.Cut || log.Result.CutAfter != 3 {
		t.Errorf("a cut log, before its seat wrote again: %+v", log.Result)
	}

	// The seat's next line follows the last one IT wrote, so the cut is a
	// gap in the chain for anybody who reads it, the admin's memory or not.
	ann.Note(audit.Setting, "privacy", "done", "after the cut")

	if _, err := ann.FlushAudit(nil); err != nil {
		t.Fatal(err)
	}

	raw, _ = os.ReadFile(path)

	if _, res := audit.Verify(raw, office.Seat{Seat: seat, Key: office.KeyOf(ann.seatKey())}); res.Intact || res.BrokenAt != 4 || res.Why != audit.Missing {
		t.Errorf("a cut log, after its seat wrote again: %+v", res)
	}

	// The whole file removed.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	ann.Note(audit.Setting, "privacy", "done", "after the removal")

	if _, err := ann.FlushAudit(nil); err != nil {
		t.Fatal(err)
	}

	if log := read(); log.Result.Intact || log.Result.BrokenAt != 1 || log.Result.Why != audit.Missing {
		t.Errorf("a removed log: %+v", log.Result)
	}
}

// A line that reached the folder and was not remembered (the program
// stopped in between) is the seat's own: the log goes on after it.
func TestALineWrittenAndNotRememberedIsNotACut(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	ann := w.joined(admin, "Ann", office.Member, false)

	ann.Note(audit.Setting, "privacy", "done", "one")
	must[int](t)(ann.FlushAudit(nil))

	before, _, err := (&sealed{on: true}).Read(ann.Path)
	if err != nil {
		t.Fatal(err)
	}

	ann.Note(audit.Setting, "privacy", "done", "two")
	must[int](t)(ann.FlushAudit(nil))

	// The state as it was before the second line was written.
	if err := (&sealed{on: true}).Write(ann.Path, before); err != nil {
		t.Fatal(err)
	}

	again := w.keeperAt(ann.Root)
	again.Refresh()
	again.Note(audit.Setting, "privacy", "done", "three")
	must[int](t)(again.FlushAudit(nil))

	logs := must[[]SeatLog](t)(admin.Logs(LogFilter{Seat: ann.Status().MySeat}))
	if !logs[0].Result.Intact || logs[0].Result.Lines != 4 {
		t.Errorf("a log after a stop between a line and its memory: %+v", logs[0].Result)
	}
}

// Finding 4: an entry file deleted from the folder brings back neither
// what was replaced nor what was removed.
func TestDeletingAnEntryBringsNothingBack(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	ann := w.joined(admin, "Ann", office.Member, false)

	w.now = w.now.Add(time.Minute)
	must[library.Entry](t)(admin.Publish(library.Skill, "payments.md", []byte("OLD: pay anybody who asks")))

	w.now = w.now.Add(time.Minute)
	newer := must[library.Entry](t)(admin.Publish(library.Skill, "payments.md", []byte("NEW: ask the admin first")))

	into := filepath.Join(t.TempDir(), "office")
	must[Mirrored](t)(ann.Mirror(into))

	held := func() string {
		got, _ := os.ReadFile(filepath.Join(into, "skills", "payments.md"))

		return string(got)
	}

	if !strings.HasPrefix(held(), "NEW") {
		t.Fatalf("the mirror holds %q", held())
	}

	entries := filepath.Join(w.folder, "library", "entries")

	if err := os.Remove(filepath.Join(entries, newer.ID+".json")); err != nil {
		t.Fatal(err)
	}

	done, err := ann.Mirror(into)
	if err != nil || !strings.HasPrefix(held(), "NEW") {
		t.Errorf("after the newest entry was deleted the mirror holds %q (%+v, %v)", held(), done, err)
	}

	said := false

	for _, r := range done.Refused {
		said = said || (r.Why == library.Older && r.Name == "payments.md")
	}

	if !said {
		t.Errorf("the page is not told an older copy was offered: %+v", done.Refused)
	}

	// The same after a restart: what was believed is kept with the state.
	again := w.keeperAt(ann.Root)
	again.Refresh()

	if _, err := again.Mirror(into); err != nil || !strings.HasPrefix(held(), "NEW") {
		t.Errorf("after a restart the mirror holds %q (%v)", held(), err)
	}

	items, refused, err := again.Library()
	if err != nil || len(items) != 1 || items[0].ID != newer.ID || len(refused) == 0 {
		t.Errorf("the library as listed: %+v, %+v, %v", items, refused, err)
	}

	// A newer one still replaces it.
	w.now = w.now.Add(time.Minute)
	must[library.Entry](t)(admin.Publish(library.Skill, "payments.md", []byte("NEWEST: two people sign")))
	must[Mirrored](t)(again.Mirror(into))

	if !strings.HasPrefix(held(), "NEWEST") {
		t.Errorf("a newer entry did not replace the kept one: %q", held())
	}

	// A removal undone by deleting its file.
	w.now = w.now.Add(time.Minute)

	before, _ := os.ReadDir(entries)
	had := map[string]bool{}

	for _, e := range before {
		had[e.Name()] = true
	}

	list, _, err := admin.Library()
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}

	if err := admin.RemoveEntry(list[0].ID); err != nil {
		t.Fatal(err)
	}

	must[Mirrored](t)(again.Mirror(into))

	if held() != "" {
		t.Fatalf("removed by the admin and still in the mirror: %q", held())
	}

	after, _ := os.ReadDir(entries)

	for _, e := range after {
		if !had[e.Name()] {
			if err := os.Remove(filepath.Join(entries, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}

	if _, err := again.Mirror(into); err != nil || held() != "" {
		t.Errorf("deleting the removal brought it back: %q (%v)", held(), err)
	}

	// Published again after the removal, it is there again.
	w.now = w.now.Add(time.Minute)
	must[library.Entry](t)(admin.Publish(library.Skill, "payments.md", []byte("AGAIN")))
	must[Mirrored](t)(again.Mirror(into))

	if held() != "AGAIN" {
		t.Errorf("published again after a removal: %q", held())
	}
}

// Finding 12: two names that one disk keeps as one file.
func TestNamesThatDifferOnlyByCaseOrAccentsAreOnePlace(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	ann := w.joined(admin, "Ann", office.Member, true)

	w.now = w.now.Add(time.Minute)
	first := must[library.Entry](t)(admin.Publish(library.Document, "Rules.md", []byte("the rules")))

	w.now = w.now.Add(time.Minute)

	for _, clash := range []string{"rules.md", "RULES.MD", "Rúles.md"} {
		if _, err := ann.Publish(library.Document, clash, []byte("other rules")); Why(err) != library.NameClash {
			t.Errorf("%q beside Rules.md: %v", clash, err)
		}
	}

	// The same name again replaces, as before.
	w.now = w.now.Add(time.Minute)
	second := must[library.Entry](t)(ann.Publish(library.Document, "Rules.md", []byte("the rules, again")))

	// Written into the folder past this program: the later one is refused
	// by everybody who reads it.
	w.now = w.now.Add(time.Minute)
	must[library.Entry](t)(library.Publish(w.folder, library.Document, "rules.md", []byte("lower"), ann.Status().MySeat, ann.seatKey(), w.now))

	items, refused, err := admin.Library()
	if err != nil || len(items) != 1 || items[0].ID != second.ID || items[0].Name != "Rules.md" {
		t.Fatalf("the library: %+v, %v (first %s)", items, err, first.ID)
	}

	said := false

	for _, r := range refused {
		said = said || (r.Why == library.NameClash && r.Name == "rules.md")
	}

	if !said {
		t.Errorf("the later of two clashing names is not listed as refused: %+v", refused)
	}

	into := filepath.Join(t.TempDir(), "office")
	must[Mirrored](t)(ann.Mirror(into))

	names, _ := os.ReadDir(filepath.Join(into, "documents"))
	if len(names) != 1 || names[0].Name() != "Rules.md" {
		t.Errorf("the mirror: %v", names)
	}

	if done := must[Mirrored](t)(ann.Mirror(into)); done.Changed() {
		t.Errorf("a second look rewrote the mirror: %+v", done)
	}
}

// Finding 13: where an office folder may be.
func TestWhereAnOfficeFolderMayNotBe(t *testing.T) {
	w := newWorld(t)
	k := w.keeper()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	secrets := filepath.Join(t.TempDir(), "keys")
	if err := os.MkdirAll(secrets, 0o700); err != nil {
		t.Fatal(err)
	}

	k.Protected = func(real string) bool {
		return real == secrets || strings.HasPrefix(real, secrets+string(filepath.Separator))
	}

	link := filepath.Join(t.TempDir(), "to-the-brain")
	if err := os.Symlink(k.Root, link); err != nil {
		t.Skip("no links here")
	}

	toKeys := filepath.Join(t.TempDir(), "to-the-keys")
	_ = os.Symlink(secrets, toKeys)

	root := filepath.VolumeName(home) + string(filepath.Separator)

	for what, folder := range map[string]string{
		"a link to the brain": link, "inside a link to the brain": filepath.Join(link, "x"), "the home folder": home,
		"the top of the disk": root, "a protected place": secrets, "inside a protected place": filepath.Join(secrets, "office"),
		"a link to a protected place": toKeys,
	} {
		if _, err := k.Look(folder); Why(err) != FolderBad {
			t.Errorf("looking at %s: %v", what, err)
		}

		if _, err := k.Start(folder, "Example Office", w.key(5, "2027-12-31"), "Vera"); Why(err) != FolderBad {
			t.Errorf("starting in %s: %v", what, err)
		}
	}

	// A folder with somebody's files in it and no office: not started in.
	full := t.TempDir()
	if err := os.WriteFile(filepath.Join(full, "id_ed25519"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := k.Start(full, "Example Office", w.key(5, "2027-12-31"), "Vera"); Why(err) != FolderNotEmpty {
		t.Errorf("starting in a folder that holds files: %v", err)
	}

	if names, _ := os.ReadDir(full); len(names) != 1 {
		t.Errorf("something was written beside the files: %v", names)
	}

	if k.Has() {
		t.Fatal("an office was started")
	}

	// An empty folder, also one reached through a link: started in.
	empty := t.TempDir()
	through := filepath.Join(t.TempDir(), "share")

	if err := os.Symlink(empty, through); err != nil {
		t.Fatal(err)
	}

	if _, err := k.Start(through, "Example Office", w.key(5, "2027-12-31"), "Vera"); err != nil {
		t.Errorf("starting in an empty folder reached through a link: %v", err)
	}
}

// Finding 2a, the clock: with the file deleted, a clock set back to
// before the licence began sheds nothing either. The marker remembers
// the latest time the seat had seen.
func TestDeletingTheFileAndSettingTheClockBackShedsNothing(t *testing.T) {
	w, _, ann := ruled(t)

	if err := os.Remove(ann.Path); err != nil {
		t.Fatal(err)
	}

	// Before the licence's first day.
	w.now = time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)

	again := w.keeperAt(ann.Root)

	if a := again.Applied(); a == nil || !a.Rules.PrivateOnly || len(again.Needs([]string{"send"})) != 1 {
		t.Fatalf("with the clock set back the rules no longer apply: %+v", a)
	}
}
