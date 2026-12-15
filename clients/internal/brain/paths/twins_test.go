package paths

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/store"
)

// twinOf makes at a byte copy of the brain at dir (a clone of its drive,
// or the folder copied by hand), whole: the database flushed first.
func twinOf(t *testing.T, dir, at string) {
	t.Helper()

	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(dir, path)
		to := filepath.Join(at, rel)

		if d.IsDir() {
			return os.MkdirAll(to, 0o700)
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		return os.WriteFile(to, raw, 0o600)
	})
	if err != nil {
		t.Fatalf("copying the brain: %v", err)
	}
}

// withDrives says the drives plugged in are the folders in base.
func withDrives(t *testing.T, base string) {
	t.Helper()

	t.Setenv("PN_SCRIPTS_ASSISTANT_DRIVES", base)

	was := mounts
	mounts = drivesHere
	t.Cleanup(func() { mounts = was })
}

func askedPaths(err error) (string, []string) {
	var asked *AskError
	if !errors.As(err, &asked) {
		return "", nil
	}

	var out []string
	for _, b := range asked.Brains {
		out = append(out, b.Path)
	}

	sort.Strings(out)

	return asked.Why, out
}

/*
 * Coordinator 14.12.2026 (a), owner „Всичко трябва да има уникален
 * номер“: two places with the same brain number and the same copy number,
 * there at the same time (the brain's folder copied by hand, its drive
 * cloned and both plugged in). Which one is the brain cannot be told by
 * its numbers, so neither is opened by itself: the person is asked, with
 * both listed. The one chosen keeps its numbers; the other is given a copy
 * number of its own when it is opened, so they are never alike again.
 */
func TestAtStartTwoPlacesWithTheSameNumbersAreAsked(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 3)
	Remember(r)
	id := withNumbers(t, r, 2, stick)

	if err := RecordKnown(r.ID, id, stick, dir); err != nil {
		t.Fatal(err)
	}

	drives := filepath.Join(t.TempDir(), "drives")
	twin := filepath.Join(drives, "STICK", "Brain")
	twinOf(t, dir, twin)
	withDrives(t, drives)

	// Written further than the brain since it was copied (coordinator
	// 15.12.2026: one no further than the brain is its backup).
	tr, _ := read(twin)
	withNumbers(t, tr, id.Generation+1, stick)

	why, both := askedPaths(func() error { _, err := Find(); return err }())
	if why != WhyTwin || len(both) != 2 || both[0] != dir || both[1] != twin {
		t.Fatalf("two alike at start: asked %q about %v", why, both)
	}

	// The person chooses the one in the home folder.
	if _, err := Choose(dir); err != nil {
		t.Fatal(err)
	}

	if got, err := Find(); err != nil || got.Path != dir {
		t.Fatalf("chosen, it does not open: %v %v", got.Path, err)
	}

	if TakeNewCopy(dir, id.Copy) {
		t.Error("the one chosen was given a new copy number")
	}

	if !TakeNewCopy(twin, id.Copy) {
		t.Error("the other one is not given a copy number of its own")
	}
}

// Chosen the other way round, the same: the one chosen keeps its numbers.
func TestTheTwinChosenIsTheBrainAndTheOtherGetsANewNumber(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 3)
	Remember(r)
	id := withNumbers(t, r, 2, stick)
	RecordKnown(r.ID, id, stick, dir)

	drives := filepath.Join(t.TempDir(), "drives")
	twin := filepath.Join(drives, "STICK", "Brain")
	twinOf(t, dir, twin)
	withDrives(t, drives)

	// Written further than the brain since it was copied (coordinator
	// 15.12.2026: one no further than the brain is its backup).
	tr, _ := read(twin)
	withNumbers(t, tr, id.Generation+1, stick)

	if _, err := Choose(twin); err != nil {
		t.Fatal(err)
	}

	if got, err := Find(); err != nil || got.Path != twin {
		t.Fatalf("the twin chosen does not open: %v %v", got.Path, err)
	}

	if TakeNewCopy(twin, id.Copy) {
		t.Error("the one chosen did not keep its numbers")
	}

	// The other is behind the one chosen: never opened by itself once
	// the chosen one's drive is out (waited for, or asked about).
	os.RemoveAll(filepath.Join(drives, "STICK"))

	if got, err := Find(); err == nil || got.Path == dir {
		t.Errorf("the copy behind the one chosen was opened by itself: %q %v", got.Path, err)
	}
}

// A twin this computer saw anywhere (the index of a look, a drive
// plugged in) is asked about as well, not only one on a drive.
func TestATwinTheIndexKnowsIsAskedToo(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 3)
	Remember(r)
	withNumbers(t, r, 1, stick)

	twin := filepath.Join(t.TempDir(), "Brain from the laptop")
	twinOf(t, dir, twin)
	tr, _ := read(twin)
	withNumbers(t, tr, 2, stick)

	if err := finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: twin, ID: r.ID}) }); err != nil {
		t.Fatal(err)
	}

	if why, both := askedPaths(func() error { _, err := Find(); return err }()); why != WhyTwin || len(both) != 2 {
		t.Fatalf("a twin in the index: asked %q about %v", why, both)
	}
}

/*
 * Not twins: the same folder seen by two paths (a link, a drive mounted
 * twice), a copy that already has its own copy number, and another brain.
 * Opened as before, nobody asked.
 */
func TestTheSameFolderByAnotherPathIsNoTwin(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 3)
	Remember(r)
	withNumbers(t, r, 1, stick)

	drives := filepath.Join(t.TempDir(), "drives")
	os.MkdirAll(filepath.Join(drives, "STICK"), 0o700)
	withDrives(t, drives)

	if err := os.Symlink(dir, filepath.Join(drives, "STICK", "Brain")); err != nil {
		t.Skip("links cannot be made here:", err)
	}

	// Another brain on the drive: other numbers.
	withFacts(t, filepath.Join(drives, "STICK", "Other"), 1)

	if got, err := Find(); err != nil || got.Path != dir {
		t.Fatalf("the same folder by a link was taken for a twin: %v %v", got.Path, err)
	}

	// A copy given its own number is not a twin either.
	twin := filepath.Join(drives, "DISK", "Brain")
	twinOf(t, dir, twin)

	db, err := store.Open(filepath.Join(twin, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	if err := db.NewCopy(); err != nil {
		t.Fatal(err)
	}

	db.Close()

	if got, err := Find(); err != nil || got.Path != dir {
		t.Fatalf("a copy with its own number was taken for a twin: %v %v", got.Path, err)
	}
}

/*
 * Review 8.2: a person's own backup of the brain is not a twin. One named
 * as a backup (Brain-backup, a folder Backups/ on the way), one written by
 * package copies (.brain-copy.json), and one behind the brain (the brain
 * written on since it was made) are left out: only a place that could be
 * the brain as far as it was written is asked about.
 */
func TestABackupOrAnOlderCopyIsNoTwin(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 3)
	Remember(r)
	withNumbers(t, r, 2, stick)

	for _, at := range []string{
		filepath.Join(home, "Brains", "Brain-backup"),
		filepath.Join(home, "Backups", "2026-12-15", "Brain"),
	} {
		twinOf(t, dir, at)
		finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: at, ID: r.ID}) })
	}

	copied := filepath.Join(home, "Copies of mine", "Brain")
	twinOf(t, dir, copied)
	os.WriteFile(filepath.Join(copied, finder.CopyMarker), []byte(`{}`), 0o600)
	finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: copied, ID: r.ID}) })

	older := filepath.Join(home, "Brain 2026-12-14")
	twinOf(t, dir, older)
	finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: older, ID: r.ID}) })

	// The brain is written on after the copy was made.
	withNumbers(t, r, 3, stick)

	if got, err := Find(); err != nil || got.Path != dir {
		t.Fatalf("a backup or an older copy was taken for a twin: %v %v", got.Path, err)
	}

	id, _ := store.IdentityOf(r.DatabasePath())
	if ahead := TwinsAhead(r.ID, id.Copy, dir); len(ahead) != 0 {
		t.Errorf("copies behind the brain are said to be ahead: %v", ahead)
	}
}

// While running, only a twin written further than the brain holds it
// back: an equal one becomes the older copy with the brain's next write.
func TestOnlyATwinWrittenFurtherIsAhead(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 1)
	id := withNumbers(t, r, 2, stick)

	twin := filepath.Join(t.TempDir(), "Brain")
	twinOf(t, dir, twin)
	finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: twin, ID: r.ID}) })

	if ahead := TwinsAhead(r.ID, id.Copy, dir); len(ahead) != 0 {
		t.Errorf("an equal twin is said to be ahead: %v", ahead)
	}

	// Coordinator 15.12.2026: as far as the brain is its backup, no twin.
	if twins := Twins(r.ID, id.Copy, dir, false); len(twins) != 0 {
		t.Errorf("a copy as far as the brain is a twin: %v", twins)
	}

	tr, _ := read(twin)
	withNumbers(t, tr, 4, clone)

	if ahead := TwinsAhead(r.ID, id.Copy, dir); len(ahead) != 1 || ahead[0] != twin {
		t.Errorf("a twin written further is not ahead: %v", ahead)
	}
}

/*
 * Coordinator 15.12.2026 on review 9.1: a dated backup made by hand or by
 * a job each day (Brain-2026-12-15, a backup stick's folder) carries the
 * brain's numbers, no further: it is a backup by definition. Never asked,
 * never holding the brain back. A remembered answer for a folder that is
 * gone is let go.
 */
func TestADailyBackupAsFarAsTheBrainIsNeverAsked(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 3)
	Remember(r)
	id := withNumbers(t, r, 2, stick)
	RecordKnown(r.ID, id, stick, dir)

	drives := filepath.Join(t.TempDir(), "drives")
	withDrives(t, drives)

	for _, at := range []string{
		filepath.Join(home, "Brains", "Brain-2026-12-15"),
		filepath.Join(drives, "BACKUP", "PN-SCRIPTS-ASSISTANT-DATA"),
	} {
		twinOf(t, dir, at)
		finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: at, ID: r.ID}) })

		if got, err := Find(); err != nil || got.Path != dir {
			t.Fatalf("a backup as far as the brain at %s: %v %v", at, got.Path, err)
		}

		if twins := Twins(r.ID, id.Copy, dir, true); len(twins) != 0 {
			t.Errorf("a backup as far as the brain is a twin: %v", twins)
		}
	}

	/*
	 * Remembered answers (review 10.3): a place waits for a copy number of
	 * its own. Kept while its drive is out; let go when its folder is there
	 * and holds no brain any more, or after the 30 days notes are kept.
	 */
	out := filepath.Join(drives, "STICK", "Brain")
	emptied := filepath.Join(home, "Brain emptied")
	deleted := filepath.Join(home, "Brain deleted")

	for _, at := range []string{out, emptied, deleted} {
		twinOf(t, dir, at)
		changeBook(func(b *knownBook) bool { b.NewCopy[at] = id.Copy; return true })
	}

	// The stick out: its folder gone, or an empty folder where it is
	// mounted (/mnt/stick).
	os.RemoveAll(filepath.Join(drives, "STICK"))
	mountedAt := filepath.Join(home, "mnt", "stick")
	os.MkdirAll(mountedAt, 0o700)
	changeBook(func(b *knownBook) bool { b.NewCopy[mountedAt] = id.Copy; return true })
	os.Remove(filepath.Join(emptied, Marker))
	os.RemoveAll(deleted)

	NoteWritten(r.ID, id, dir)

	book := readBook()
	if _, waits := book.NewCopy[out]; !waits {
		t.Error("the answer for a drive taken out was let go")
	}

	if _, waits := book.NewCopy[mountedAt]; !waits {
		t.Error("the answer for a drive out, its mount folder empty, was let go")
	}

	if _, waits := book.NewCopy[emptied]; waits {
		t.Error("a wait for a folder that holds no brain any more is kept")
	}

	if _, waits := book.NewCopy[deleted]; !waits {
		t.Error("a wait for a folder not there was let go before 30 days")
	}

	changeBook(func(b *knownBook) bool {
		for at := range b.NewCopySince {
			b.NewCopySince[at] = time.Now().Add(-KeepNotes - time.Hour)
		}

		return true
	})

	if book := readBook(); len(book.NewCopy) != 0 || len(book.NewCopySince) != 0 {
		t.Errorf("waits older than 30 days are kept: %v %v", book.NewCopy, book.NewCopySince)
	}
}

// said adds what was said to the brain at dir (a fact each), as a run
// there would.
func said(t *testing.T, dir string, facts ...string) {
	t.Helper()

	db, err := store.Open(filepath.Join(dir, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, f := range facts {
		if _, err := db.AddFact("person", f, nil); err != nil {
			t.Fatal(err)
		}
	}

	db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
}

/*
 * Review 10.2, coordinator 15.12.2026: a copy is a backup only when it is
 * not ahead and the brain holds all it holds. A clone used on a laptop
 * holds what was said there: as many writes as the brain, or fewer, it
 * has grown apart and is asked about, never hidden. A backup taken
 * before the brain went on (as many writes, less said) stays a backup.
 */
func TestACopyThatGrewApartIsAskedWhateverItsCount(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 3)
	Remember(r)
	id := withNumbers(t, r, 2, stick)
	RecordKnown(r.ID, id, stick, dir)

	backup := filepath.Join(home, "Brain 2026-12-15")
	twinOf(t, dir, backup)
	finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: backup, ID: r.ID}) })

	laptop := filepath.Join(t.TempDir(), "Brain on the stick")
	twinOf(t, dir, laptop)
	finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: laptop, ID: r.ID}) })

	// The brain goes on at home; the stick is used on the laptop.
	said(t, dir, "said at home")
	said(t, laptop, "said on the laptop, and more of it")

	why, both := askedPaths(func() error { _, err := Find(); return err }())
	if why != WhyTwin || len(both) != 2 || both[0] != dir || both[1] != laptop {
		t.Fatalf("a copy grown apart at the same count: asked %q about %v", why, both)
	}

	if ahead := TwinsAhead(r.ID, id.Copy, dir); len(ahead) != 1 || ahead[0] != laptop {
		t.Errorf("while running, a copy grown apart does not hold the brain back: %v", ahead)
	}

	// Fewer writes on the stick than at home: still grown apart.
	withNumbers(t, r, 5, stick)

	if twins := Twins(r.ID, id.Copy, dir, false); len(twins) != 1 || twins[0] != laptop {
		t.Errorf("a copy grown apart with fewer writes is hidden: %v", twins)
	}
}

/*
 * Reviews 11.2 and 11.3: whether a copy has grown apart is read once for
 * each state of its files (a backup never written again is read once,
 * however often the index changes), and a copy that cannot be read (half
 * written by a backup job) is not taken for a twin: it neither holds the
 * brain back nor is asked about, and is read again once its files change.
 */
func TestACopyIsReadOnceForEachStateAndAnUnreadableOneIsNoTwin(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 2)
	Remember(r)
	id := withNumbers(t, r, 2, stick)

	laptop := filepath.Join(t.TempDir(), "Brain on the stick")
	twinOf(t, dir, laptop)
	finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: laptop, ID: r.ID}) })

	reads, broken := 0, true
	was := behind
	behind = func(copy, brain string) (bool, error) {
		reads++
		if broken {
			return false, errors.New("database disk image is malformed")
		}

		return was(copy, brain)
	}
	t.Cleanup(func() { behind = was })

	if twins := Twins(r.ID, id.Copy, dir, false); len(twins) != 0 {
		t.Errorf("a copy that cannot be read is a twin: %v", twins)
	}

	// Copied whole now, and written on the laptop: read again, a twin.
	broken = false
	said(t, laptop, "said on the laptop")

	for range 3 {
		if twins := Twins(r.ID, id.Copy, dir, false); len(twins) != 1 {
			t.Fatalf("a copy grown apart: %v", twins)
		}
	}

	if reads != 2 {
		t.Errorf("read %d times for two states of the copy", reads)
	}
}

// Review 12.2: what was read against one brain is not taken for another,
// nor for the same brain written on since.
func TestWhatACopyWasReadAgainstIsPartOfIt(t *testing.T) {
	reads := 0
	was := behind
	behind = func(copy, brain string) (bool, error) { reads++; return true, nil }
	t.Cleanup(func() { behind = was })

	db := filepath.Join(t.TempDir(), "brain.sqlite")
	os.WriteFile(db, []byte("x"), 0o600)

	grownApart(db, "/a/brain.sqlite", 2)
	grownApart(db, "/a/brain.sqlite", 2)
	grownApart(db, "/b/brain.sqlite", 2)
	grownApart(db, "/a/brain.sqlite", 3)

	if reads != 3 {
		t.Errorf("read %d times for three brains or states", reads)
	}
}
