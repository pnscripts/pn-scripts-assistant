package brain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/deviceid"
	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/store"
)

// placed is a test brain kept where a person keeps one (not a temporary
// folder, for the finder), with its marker, watched as the program does.
func placed(t *testing.T, id string) *Brain {
	t.Helper()

	b := testBrain(t)

	was := finder.TemporaryBases
	finder.TemporaryBases = func() []string { return []string{"/nowhere-temporary"} }
	t.Cleanup(func() { finder.TemporaryBases = was })

	mark, _ := json.Marshal(map[string]any{"id": id, "schema": 1})
	if err := os.WriteFile(filepath.Join(b.Root, paths.Marker), mark, 0o600); err != nil {
		t.Fatal(err)
	}

	b.Finding = Finding{On: true, ID: id}

	return b
}

func noteFile(t *testing.T) string {
	t.Helper()

	dir, err := account.ConfigDir()
	if err != nil {
		t.Fatal(err)
	}

	return filepath.Join(dir, paths.Name, "last-root.json")
}

func writeTheNote(t *testing.T, path, id string) {
	t.Helper()

	raw, _ := json.Marshal(map[string]string{"path": path, "id": id})
	os.MkdirAll(filepath.Dir(noteFile(t)), 0o700)

	if err := os.WriteFile(noteFile(t), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func theNote(t *testing.T) string {
	raw, _ := os.ReadFile(noteFile(t))

	var n struct{ Path string }
	json.Unmarshal(raw, &n)

	return n.Path
}

// forgetTheNote leaves the account with no note and no index, as found.
func forgetTheNote(t *testing.T) {
	t.Helper()

	index, _ := finder.IndexPath()

	os.Remove(noteFile(t))
	os.Remove(index)
	t.Cleanup(func() { os.Remove(noteFile(t)); os.Remove(index) })
}

func TestTheNoteIsPutBackFromTheBrainThatIsOpen(t *testing.T) {
	forgetTheNote(t)

	b := placed(t, "brain-a")

	if !b.mendTheNote() {
		t.Fatal("a missing note was not written again")
	}

	if got := theNote(t); got != b.Root {
		t.Errorf("the note names %q, want %q", got, b.Root)
	}

	// A note that was missing leaves nothing to put back.
	if n := b.Notices(); len(n) != 1 || n[0].What != "note" || n[0].Undo {
		t.Errorf("told %+v", n)
	}

	if b.mendTheNote() {
		t.Error("a note that is right was written again")
	}

	// A note naming a test's folder (08.12.2026) is put right.
	writeTheNote(t, "/tmp/TestSomething123/001/brain", "x")
	finder.TemporaryBases = func() []string { return []string{"/tmp/TestSomething123"} }

	if !b.mendTheNote() || theNote(t) != b.Root {
		t.Errorf("a note naming a temporary folder was left: %q", theNote(t))
	}

	// Said once, however often it is put right.
	if n := b.Notices(); len(n) != 1 {
		t.Errorf("told %d times", len(n))
	}

	// The wrong note it replaced is kept, and can be put back.
	if k, err := paths.Undo(); err != nil || k.Path != "/tmp/TestSomething123/001/brain" {
		t.Errorf("undo: %+v %v", k, err)
	}
}

func TestANoteNamingAnotherRealBrainIsLeftAlone(t *testing.T) {
	forgetTheNote(t)

	b := placed(t, "brain-a")
	other := t.TempDir()
	writeTheNote(t, other, "brain-b")

	if b.mendTheNote() {
		t.Error("the note naming another brain was written over")
	}

	if theNote(t) != other {
		t.Errorf("the note names %q", theNote(t))
	}
}

func TestABrainInATemporaryFolderNeverWritesTheNote(t *testing.T) {
	forgetTheNote(t)

	b := placed(t, "brain-a")
	finder.TemporaryBases = func() []string { return []string{filepath.Dir(b.Root)} }

	if b.mendTheNote() {
		t.Error("a brain in a temporary folder wrote the note")
	}

	if _, err := os.Stat(noteFile(t)); err == nil {
		t.Error("the note exists")
	}

	borrowed := placed(t, "brain-c")
	borrowed.Finding.Borrowed = true

	if borrowed.mendTheNote() {
		t.Error("a brain borrowed for this run wrote the note")
	}
}

/*
 * The brain is moved while a question is being answered: the note is
 * written to name where it went at once, and the program reopens there
 * only once the answer is finished.
 */
func TestAMovedBrainIsReopenedBetweenAnswersNotInOne(t *testing.T) {
	forgetTheNote(t)

	was := answerCheck
	answerCheck = 10 * time.Millisecond
	t.Cleanup(func() { answerCheck = was })

	b := placed(t, "brain-a")

	var reopened atomic.Int32
	b.Finding.Relaunch = func() error { reopened.Add(1); return nil }

	progress.StartedATurn()

	now := t.TempDir()
	b.brainGone(b.Root, now)
	b.brainGone(b.Root, now)

	if theNote(t) != now {
		t.Errorf("the note names %q, want %q", theNote(t), now)
	}

	time.Sleep(100 * time.Millisecond)

	if reopened.Load() != 0 {
		t.Fatal("reopened in the middle of an answer")
	}

	progress.FinishedATurn()

	deadline := time.Now().Add(5 * time.Second)
	for reopened.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	time.Sleep(50 * time.Millisecond)

	if got := reopened.Load(); got != 1 {
		t.Errorf("reopened %d times, want once", got)
	}

	if n := b.Notices(); len(n) != 1 || n[0].What != "moved" || n[0].Now != now {
		t.Errorf("told %+v", n)
	}
}

func TestABrainNotFoundIsSaidAndNothingWritten(t *testing.T) {
	forgetTheNote(t)

	b := placed(t, "brain-a")
	b.brainGone(b.Root, "")

	if _, err := os.Stat(noteFile(t)); err == nil {
		t.Error("the note was written for a brain that was not found")
	}

	if n := b.Notices(); len(n) != 1 || n[0].What != "gone" || n[0].Undo {
		t.Errorf("told %+v", n)
	}
}

func TestASkillsFolderThatMovedIsFollowedAndTheSettingsKept(t *testing.T) {
	forgetTheNote(t)

	b := placed(t, "brain-a")
	was, now, mine := t.TempDir(), t.TempDir(), t.TempDir()

	if _, err := b.ChangeConfig(func(c *config.Config) {
		c.SkillFolders = strings.Join([]string{was, mine}, string(filepath.ListSeparator))
	}); err != nil {
		t.Fatal(err)
	}

	// A folder the settings do not name changes nothing.
	b.skillsMoved(t.TempDir(), now)

	if len(b.Notices()) != 0 {
		t.Fatal("a folder the settings do not name was followed")
	}

	b.skillsMoved(was, now)

	if got := b.skillFolders(); len(got) != 2 || got[0] != now || got[1] != mine {
		t.Errorf("skill folders %q", got)
	}

	kept, _ := os.ReadDir(filepath.Join(b.Root, config.KeptFolder))
	if len(kept) != 1 {
		t.Fatalf("%d copies of the settings kept", len(kept))
	}

	raw, _ := os.ReadFile(filepath.Join(b.Root, config.KeptFolder, kept[0].Name()))
	if !strings.Contains(string(raw), was) {
		t.Error("the kept copy is not the settings as they were")
	}

	if n := b.Notices(); len(n) != 1 || n[0].What != "skills" {
		t.Errorf("told %+v", n)
	}
}

func TestSayingSomethingIsUsingTheProgram(t *testing.T) {
	b := testBrain(t)

	if b.InUse() {
		t.Fatal("in use before anything was said")
	}

	b.Said()

	if !b.InUse() {
		t.Error("not in use just after something was said")
	}

	b.found.lastSaid.Store(time.Now().Add(-4 * time.Minute).UnixNano())

	if b.InUse() {
		t.Error("still in use four minutes later")
	}
}

/*
 * Review 2.7: a drive pulled out and plugged back between two looks of
 * the drive check is never seen gone, so the brain was never opened
 * again and went on writing into the file that left. The look sees the
 * file at the brain's place is another, and opens it again.
 */
func TestADriveBackBetweenTwoLooksIsOpenedAgain(t *testing.T) {
	b := testBrain(t)

	if err := os.WriteFile(filepath.Join(b.Root, ".brain-root.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	b.DB.NewConversation("Before")

	if _, err := b.DB.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}

	// The same drive back: the same bytes, another file.
	file := filepath.Join(b.Root, "brain.sqlite")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	os.Rename(file, file+".left")

	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	// Opened once two looks in a row see the place unchanged (review 23.1).
	b.lookAtTheDrive()
	b.lookAtTheDrive()

	if b.DB.Replaced() {
		t.Fatal("the brain was not opened again")
	}

	c, _ := b.DB.NewConversation("After")

	if _, err := b.DB.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}

	back, err := store.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()

	if ok, _ := back.ConversationExists(c); !ok {
		t.Error("what was said after went into the file that left")
	}
}

/*
 * Review 4.1: while the program runs, another stick plugged in at the
 * place of the brain's drive (the same drive name, a brain in the same
 * folder) was opened as the brain, and what was said while the drive was
 * out was written into it. The brain at the place must be this brain: a
 * marker with another id, or one that cannot be read, is the drive still
 * away, and nothing is opened or written there.
 */
func TestAnotherBrainAtTheDrivesPlaceIsNotOpened(t *testing.T) {
	for _, marker := range []string{`{"id":"someone-else"}`, `not a marker`} {
		b := testBrain(t)
		b.Finding.ID = "this-brain"

		place := filepath.Join(b.Root, ".brain-root.json")
		if err := os.WriteFile(place, []byte(`{"id":"this-brain"}`), 0o600); err != nil {
			t.Fatal(err)
		}

		b.lookAtTheDrive()

		if gone, _ := b.DriveGone(); gone {
			t.Fatalf("the brain's own marker counts as gone")
		}

		// The drive leaves; another stick comes at its place.
		b.DB.NewConversation("Before")

		file := filepath.Join(b.Root, "brain.sqlite")
		os.Rename(file, file+".left")
		os.Remove(place)
		b.lookAtTheDrive()

		if err := os.WriteFile(place, []byte(marker), 0o600); err != nil {
			t.Fatal(err)
		}

		b.lookAtTheDrive()

		if gone, _ := b.DriveGone(); !gone {
			t.Errorf("%s: another brain at the place was taken for the drive back", marker)
		}

		if _, err := os.Stat(file); err == nil {
			t.Errorf("%s: a database was opened at the other brain's place", marker)
		}
	}
}

/*
 * Owner 14.12.2026, while running: the brain's drive comes back, and what
 * is at its place carries the brain's numbers but is not the brain as this
 * computer left it (an older copy restored there). Not opened, not
 * written: the drive counts as still away, and the person is told once.
 */
func TestWhileRunningAnOlderCopyAtThePlaceIsNotOpened(t *testing.T) {
	b := testBrain(t)
	b.Finding.ID = "this-brain"

	place := filepath.Join(b.Root, ".brain-root.json")
	if err := os.WriteFile(place, []byte(`{"id":"this-brain"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	id, err := b.DB.Identity()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := b.DB.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(b.Root, "brain.sqlite")
	older, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	// This computer saw it written further than the copy is.
	if err := paths.RecordKnown("this-brain", store.Identity{Copy: id.Copy, Generation: 9}, deviceid.ID{}, b.Root); err != nil {
		t.Fatal(err)
	}

	b.lookAtTheDrive()

	// The drive leaves; the older copy comes back at its place.
	os.Rename(file, file+".left")
	os.Remove(place)
	b.lookAtTheDrive()

	if err := os.WriteFile(file, older, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(place, []byte(`{"id":"this-brain"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	b.lookAtTheDrive()
	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); !gone {
		t.Error("an older copy at the place was taken for the drive back")
	}

	asks := 0

	for _, n := range b.Notices() {
		if n.What == "ask" {
			asks++
		}
	}

	if asks != 1 {
		t.Errorf("the person was told %d times, want once", asks)
	}

	/*
	 * Review 6.4: the brain's own drive comes back and is opened; another
	 * day the older copy is there again. Told again: what was told once
	 * is not told for ever.
	 */
	// The brain's own file was written as far as noted (generation 9).
	if _, err := b.DB.SQL().Exec(`INSERT INTO brain_identity (name, value) VALUES ('generation', '9')
		ON CONFLICT(name) DO UPDATE SET value = '9'`); err != nil {
		t.Fatal(err)
	}

	if _, err := b.DB.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(file+".left", file); err != nil {
		t.Fatal(err)
	}

	// Opened once two looks in a row see the place unchanged (review 23.1).
	b.lookAtTheDrive()
	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); gone {
		t.Fatal("the brain's own file back is not opened")
	}

	os.Rename(file, file+".left")
	os.Remove(place)
	b.lookAtTheDrive()
	os.WriteFile(file, older, 0o600)
	os.WriteFile(place, []byte(`{"id":"this-brain"}`), 0o600)

	if err := paths.RecordKnown("this-brain", store.Identity{Copy: id.Copy, Generation: 9}, deviceid.ID{}, b.Root); err != nil {
		t.Fatal(err)
	}

	// Its numbers are read once the place has stopped changing (two looks,
	// review 23.1).
	b.lookAtTheDrive()
	b.lookAtTheDrive()

	asks = 0

	for _, n := range b.Notices() {
		if n.What == "ask" {
			asks++
		}
	}

	if asks != 2 {
		t.Errorf("held back a second time, the person was told %d times in all, want 2", asks)
	}
}

// While running, each generation seen written onto the drive is noted on
// this computer, so a copy made before it is known to be older at start.
func TestWhatWasWrittenIsNotedOnThisComputer(t *testing.T) {
	b := testBrain(t)
	b.Finding.ID = "this-brain"

	j, err := store.OpenJournal(filepath.Join(t.TempDir(), "brain.journal"))
	if err != nil {
		t.Fatal(err)
	}

	b.DB.UseJournal(j)
	t.Cleanup(func() { b.DB.UseJournal(nil); j.Close() })

	conv, _ := b.DB.NewConversation("One")
	b.DB.AddMessage(conv, "user", "", "", "hello")
	b.replayAndSettle()

	id, _ := b.DB.Identity()
	if id.Generation < 1 {
		t.Fatalf("generation %d after something new was settled", id.Generation)
	}

	if v := paths.CheckKnown("this-brain", store.Identity{Copy: id.Copy, Generation: id.Generation - 1}, deviceid.ID{}); v.OK {
		t.Error("a copy one generation behind is not known to be older")
	}
}

/*
 * Found by the soak: the brain was moved while the program ran, and the
 * next import of skills made its folders again at the old place (and the
 * session's last note went into them), leaving a ghost of the brain where
 * it was. Nothing is written at a place the brain has left.
 */
func TestNothingIsMadeAgainWhereTheBrainWas(t *testing.T) {
	b := testBrain(t)

	old := b.Root
	moved := old + "-moved"

	if err := os.Rename(old, moved); err != nil {
		t.Fatal(err)
	}

	b.importSkills()

	if _, err := os.Stat(old); err == nil {
		t.Error("the folder the brain left was made again")
	}
}

/*
 * The same for everything the person can do while the brain is away: a
 * document added, a skill or a specialist saved, the skills folder
 * followed (review 7.1). What a writer makes in the brain it makes
 * through inroot, so none of them can.
 */
func TestNothingThePersonDoesMakesAgainWhereTheBrainWas(t *testing.T) {
	b := testBrain(t)

	old := b.Root

	if err := os.Rename(old, old+"-moved"); err != nil {
		t.Fatal(err)
	}

	if _, err := b.AddDocument("notes.md", strings.NewReader("# Notes\nThe garden is dug in spring.\n")); err == nil {
		t.Error("a document was said to be kept where the brain is not")
	}

	b.importSkills()
	b.skillsMoved(filepath.Join(old, "skills-a"), filepath.Join(old, "skills-b"))

	if _, err := os.Stat(old); err == nil {
		t.Error("the folder the brain left was made again")
	}
}

/*
 * And whatever made the folder again at a place the brain was (a version
 * before inroot, a writer it does not stand in front of), the opening
 * where the brain is now folds it in: the place the note said it was
 * (MovedFrom), and the places the kept notes name for the same brain.
 */
func TestTheOpeningFoldsInAGhostWhereTheBrainWas(t *testing.T) {
	b := testBrain(t)
	b.Finding.ID = "4242"

	saw := filepath.Join(t.TempDir(), "Brain")
	noted := filepath.Join(t.TempDir(), "Brain")

	/*
	 * The kept notes: it was at saw, then at noted, then here; each note
	 * replaced when the brain was found moved away (brainGone, or a start
	 * finding it elsewhere). The ghosts are written after that, as by a
	 * run saving while it was away (review 10.1).
	 */
	paths.Remember(paths.Root{Path: saw, ID: "4242"})
	paths.Remember(paths.Root{Path: noted, ID: "4242"})
	paths.Remember(paths.Root{Path: b.Root, ID: "4242"})

	os.MkdirAll(filepath.Join(saw, "skills"), 0o700)
	os.WriteFile(filepath.Join(saw, "skills", "travel.md"), []byte("saved while it was away"), 0o600)

	os.MkdirAll(filepath.Join(noted, "agents"), 0o700)
	os.WriteFile(filepath.Join(noted, "agents", "alex.md"), []byte("alex"), 0o600)

	// What was at a place before the brain moved away is no ghost: a
	// folder holding such a file is left as it is.
	before := filepath.Join(t.TempDir(), "Brain")
	os.MkdirAll(filepath.Join(before, "skills"), 0o700)
	os.WriteFile(filepath.Join(before, "skills", "mine.md"), []byte("from before"), 0o600)
	long := time.Now().Add(-48 * time.Hour)
	os.Chtimes(filepath.Join(before, "skills", "mine.md"), long, long)
	paths.Remember(paths.Root{Path: before, ID: "4242"})
	paths.Remember(paths.Root{Path: b.Root, ID: "4242"})

	// Another brain's old place is not this brain's ghost.
	other := filepath.Join(t.TempDir(), "Other")
	os.MkdirAll(filepath.Join(other, "skills"), 0o700)
	os.WriteFile(filepath.Join(other, "skills", "x.md"), []byte("theirs"), 0o600)
	paths.Remember(paths.Root{Path: other, ID: "77"})
	paths.Remember(paths.Root{Path: b.Root, ID: "4242"})

	b.FoldInWhereItWas(saw)

	for _, ghost := range []string{saw, noted} {
		if _, err := os.Stat(ghost); err == nil {
			t.Errorf("the ghost at %s is still there", ghost)
		}
	}

	for rel, want := range map[string]string{"skills/travel.md": "saved while it was away", "agents/alex.md": "alex"} {
		if raw, _ := os.ReadFile(filepath.Join(b.Root, rel)); string(raw) != want {
			t.Errorf("%s in the brain is %q", rel, raw)
		}
	}

	if _, err := os.Stat(filepath.Join(other, "skills", "x.md")); err != nil {
		t.Error("another brain's old place was folded in")
	}

	if raw, _ := os.ReadFile(filepath.Join(before, "skills", "mine.md")); string(raw) != "from before" {
		t.Error("a file from before the brain moved away was taken")
	}
}

// A folder where the brain was holding the person's own files is left as
// it is, and the person is told once (coordinator 15.12.2026).
func TestAFolderWhereTheBrainWasWithThePersonsFilesIsToldAbout(t *testing.T) {
	b := testBrain(t)
	b.Finding.ID = "4242"

	stick := filepath.Join(t.TempDir(), "USB")
	os.MkdirAll(filepath.Join(stick, "Photos"), 0o700)
	os.WriteFile(filepath.Join(stick, "Photos", "sea.jpg"), []byte("a photo"), 0o600)

	b.FoldInWhereItWas(stick)
	b.FoldInWhereItWas(stick)

	if raw, _ := os.ReadFile(filepath.Join(stick, "Photos", "sea.jpg")); string(raw) != "a photo" {
		t.Error("the person's photo was touched")
	}

	left := 0
	for _, n := range b.Notices() {
		if n.What == "left" && n.Was == stick && n.Now == b.Root {
			left++
		}
	}

	if left != 1 {
		t.Errorf("told %d times about a folder left as it is: %+v", left, b.Notices())
	}
}

/*
 * Coordinator 14.12.2026 (a), while running: a place with the very same
 * brain and copy numbers as the open brain appears (its drive cloned and
 * plugged in, its folder copied by hand), and this computer sees it (the
 * index of the drives plugged in and of its looks). Which one is the
 * brain cannot be told by the numbers: neither is written, what is said
 * is kept on this computer as while the drive is away, and the person is
 * told once to choose (starting again asks which). Gone again, the brain
 * is written as before.
 */
func TestWhileRunningATwinHoldsTheBrainBack(t *testing.T) {
	b := testBrain(t)
	b.Finding.ID = "this-brain"

	place := filepath.Join(b.Root, ".brain-root.json")
	if err := os.WriteFile(place, []byte(`{"id":"this-brain"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := b.DB.Identity(); err != nil {
		t.Fatal(err)
	}

	if _, err := b.DB.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}

	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); gone {
		t.Fatal("the brain alone is held back")
	}

	twin := filepath.Join(t.TempDir(), "Brain")
	os.MkdirAll(twin, 0o700)

	for _, name := range []string{".brain-root.json", "brain.sqlite"} {
		raw, err := os.ReadFile(filepath.Join(b.Root, name))
		if err != nil {
			t.Fatal(err)
		}

		os.WriteFile(filepath.Join(twin, name), raw, 0o600)
	}

	if err := finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: twin, ID: "this-brain"}) }); err != nil {
		t.Fatal(err)
	}

	b.lookAtTheDrive()
	b.lookAtTheDrive()

	// Review 8.2: as far as the brain and no further (a copy made by hand
	// just now): told, not held back; the brain's next write makes it
	// the older copy.
	if gone, _ := b.DriveGone(); gone {
		t.Fatal("a twin no further than the brain held it back")
	}

	// Written further than the brain since: it has been the brain there.
	look, err := store.Open(filepath.Join(twin, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := look.SQL().Exec(`INSERT INTO brain_identity (name, value) VALUES ('generation', '99')
		ON CONFLICT(name) DO UPDATE SET value = '99'`); err != nil {
		t.Fatal(err)
	}

	look.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	look.Close()
	finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: twin, ID: "this-brain"}) })

	b.lookAtTheDrive()
	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); !gone {
		t.Fatal("a twin written further did not hold the brain back")
	}

	asks := 0

	for _, n := range b.Notices() {
		if n.What == "ask" && n.Now == paths.WhyTwin {
			asks++
		}
	}

	if asks != 1 {
		t.Errorf("the person was told %d times, want once", asks)
	}

	os.RemoveAll(twin)
	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); gone {
		t.Error("the twin gone, the brain is still held back")
	}
}
