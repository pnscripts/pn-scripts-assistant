package paths

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/store"
)

// machine is a computer with nobody's drives, a home and a settings folder
// of its own.
func machine(t *testing.T) (home string) {
	t.Helper()

	real := mounts
	mounts = func() []string { return nil }
	t.Cleanup(func() { mounts = real })

	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("APPDATA", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	setEnv(t, "DATA_ROOT", "")
	setEnv(t, "SEARCH_PATHS", "")

	return home
}

// withFacts makes a brain at dir holding n remembered things.
func withFacts(t *testing.T, dir string, n int) Root {
	t.Helper()

	r, err := Create(dir)
	if err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(r.DatabasePath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for i := 0; i < n; i++ {
		if _, err := db.AddFact("person", fmt.Sprintf("fact %d of %s", i, r.ID), nil); err != nil {
			t.Fatal(err)
		}
	}

	return r
}

func writeNote(t *testing.T, path, id string) {
	t.Helper()

	file, err := pointerFile()
	if err != nil {
		t.Fatal(err)
	}

	os.MkdirAll(filepath.Dir(file), 0o700)

	if err := os.WriteFile(file, []byte(fmt.Sprintf(`{"path":%q,"id":%q}`, path, id)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func noteNow(t *testing.T) string {
	t.Helper()

	p, _, ok := lastKnown()
	if !ok {
		return ""
	}

	return p
}

/*
 * The fault of 08.12.2026: a test wrote down a folder under /tmp as the
 * place of the brain. The person's own brain, in the home folder, is
 * opened; the note is written again to name it, the old one is kept, and
 * putting it back is one call.
 */
func TestANoteNamingATestsFolderIsNotBelieved(t *testing.T) {
	home := machine(t)
	mine := withFacts(t, HomeRoot(), 12)

	scratch := filepath.Join(t.TempDir(), "TestServer1", "001")
	test := withFacts(t, scratch, 3)
	asTemporary(t, filepath.Dir(filepath.Dir(scratch)))
	writeNote(t, scratch, test.ID)

	found, err := FindOrCreate()
	if err != nil {
		t.Fatal(err)
	}

	if found.Path != mine.Path || found.ID != mine.ID || found.Chosen == "" {
		t.Fatalf("opened %s (%s), want the person's own at %s", found.Path, found.Chosen, mine.Path)
	}

	if got := noteNow(t); got != mine.Path {
		t.Errorf("the note now names %q", got)
	}

	kept := History()
	if len(kept) != 1 || kept[0].Path != scratch || kept[0].ID != test.ID {
		t.Fatalf("the note it replaced was not kept: %+v", kept)
	}

	if _, err := Undo(); err != nil {
		t.Fatal(err)
	}

	if got := noteNow(t); got != scratch {
		t.Errorf("after undo the note names %q, want the one before", got)
	}

	_ = home
}

func TestATestsFolderAloneIsAskedAboutNotOpened(t *testing.T) {
	machine(t)

	scratch := filepath.Join(t.TempDir(), "TestServer1", "001")
	test := withFacts(t, scratch, 3)
	asTemporary(t, filepath.Dir(filepath.Dir(scratch)))
	writeNote(t, scratch, test.ID)

	_, err := FindOrCreate()

	var ask *AskError
	if !errors.As(err, &ask) || len(ask.Brains) != 1 || ask.Brains[0].Path != scratch {
		t.Fatalf("got %v, want to be asked about the test's brain", err)
	}

	if _, err := os.Stat(HomeRoot()); err == nil {
		t.Error("a new brain was made while one with something in it was waiting to be chosen")
	}
}

func TestAnEmptyTestsFolderIsLeftAndANewBrainMade(t *testing.T) {
	machine(t)

	scratch := filepath.Join(t.TempDir(), "TestServer1", "001")
	test := withFacts(t, scratch, 0)
	asTemporary(t, filepath.Dir(filepath.Dir(scratch)))
	writeNote(t, scratch, test.ID)

	found, err := FindOrCreate()
	if err != nil {
		t.Fatal(err)
	}

	if found.Path != HomeRoot() {
		t.Errorf("opened %s, want a new brain in the home folder", found.Path)
	}
}

func TestABrokenNoteIsMendedByWhatIsThere(t *testing.T) {
	machine(t)
	mine := withFacts(t, HomeRoot(), 4)

	file, _ := pointerFile()
	os.MkdirAll(filepath.Dir(file), 0o700)
	os.WriteFile(file, []byte(`{"path":`), 0o600)

	found, err := FindOrCreate()
	if err != nil || found.Path != mine.Path {
		t.Fatalf("with a broken note: %v, %v", found.Path, err)
	}

	if got := noteNow(t); got != mine.Path {
		t.Errorf("the note was not mended: %q", got)
	}
}

func TestTwoDifferentBrainsAreAskedAbout(t *testing.T) {
	home := machine(t)
	withFacts(t, filepath.Join(home, "Documents", "work-brain"), 5)
	withFacts(t, filepath.Join(home, "Documents", "home-brain"), 7)

	_, err := FindOrCreate()

	var ask *AskError
	if !errors.As(err, &ask) || len(ask.Brains) != 2 {
		t.Fatalf("got %v, want to be asked which of the two", err)
	}

	for _, b := range ask.Brains {
		if b.Facts == 0 || b.ID == "" || b.LastChange.IsZero() {
			t.Errorf("a brain is listed without what a person chooses by: %+v", b)
		}
	}
}

func TestABrainMovedByHandIsFollowedAndABackupIsNot(t *testing.T) {
	home := machine(t)
	was := withFacts(t, HomeRoot(), 9)

	if _, err := FindOrCreate(); err != nil {
		t.Fatal(err)
	}

	// Copied by hand to a backup folder, then the brain moved elsewhere
	// (the backup's file is touched later, so it is the newer of the two).
	backup := filepath.Join(home, "backup", "brain")
	copyTree(t, HomeRoot(), backup)

	moved := filepath.Join(home, "Documents", "brain")
	os.MkdirAll(filepath.Dir(moved), 0o700)

	if err := os.Rename(HomeRoot(), moved); err != nil {
		t.Fatal(err)
	}

	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(backup, "brain.sqlite"), later, later)

	found, err := FindOrCreate()
	if err != nil {
		t.Fatal(err)
	}

	if found.Path != moved || found.MovedFrom != was.Path {
		t.Errorf("opened %s (moved from %q), want %s", found.Path, found.MovedFrom, moved)
	}

	if got := noteNow(t); got != moved {
		t.Errorf("the note names %q", got)
	}
}

func TestNoNewBrainIsMadeOverOneThatIsGone(t *testing.T) {
	home := machine(t)
	kept := filepath.Join(home, "Documents", "brain")
	r := withFacts(t, kept, 3)

	if _, err := Choose(kept); err != nil {
		t.Fatal(err)
	}

	os.RemoveAll(kept)

	// An empty brain in the home folder from some earlier day.
	if _, err := Create(HomeRoot()); err != nil {
		t.Fatal(err)
	}

	_, err := FindOrCreate()

	var away *AwayError
	if !errors.As(err, &away) || away.Path != kept {
		t.Fatalf("got %v, want to be told the brain at %s is away", err, kept)
	}

	_ = r
}

func TestLookingForTheBrainChangesNothingItLooksInto(t *testing.T) {
	home := machine(t)
	a := withFacts(t, filepath.Join(home, "one"), 2)
	b := withFacts(t, filepath.Join(home, "two"), 2)

	before := state(t, a.Path) + state(t, b.Path)

	if _, err := FindOrCreate(); err == nil {
		t.Fatal("two brains and no question")
	}

	if after := state(t, a.Path) + state(t, b.Path); after != before {
		t.Errorf("looking changed a brain:\n%s\n%s", before, after)
	}
}

func TestOldNotesAreLetGoAfterThirtyDays(t *testing.T) {
	machine(t)

	dir, err := historyFolder()
	if err != nil {
		t.Fatal(err)
	}

	os.MkdirAll(dir, 0o700)

	old := time.Now().Add(-KeepNotes - time.Hour).UTC()
	os.WriteFile(filepath.Join(dir, "1.json"), []byte(fmt.Sprintf(`{"path":%q,"id":"1","at":%q}`, native("/a"), old.Format(time.RFC3339Nano))), 0o600)
	os.WriteFile(filepath.Join(dir, "2.json"), []byte(fmt.Sprintf(`{"path":%q,"id":"2","at":%q}`, native("/b"), time.Now().UTC().Format(time.RFC3339Nano))), 0o600)

	list := History()
	if len(list) != 1 || list[0].Path != native("/b") {
		t.Errorf("kept %+v", list)
	}

	if _, err := os.Stat(filepath.Join(dir, "1.json")); err == nil {
		t.Error("a note older than thirty days is still there")
	}
}

func TestTheFinderAndThePathsAgreeOnNames(t *testing.T) {
	if finder.Marker != Marker || finder.DataFolders[0] != DataFolder || finder.DataFolders[1] != LegacyData || finder.Name != Name {
		t.Error("package finder and package paths name the same files differently")
	}
}

func state(t *testing.T, dir string) string {
	t.Helper()

	var b strings.Builder

	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, _ := d.Info()
		raw, _ := os.ReadFile(p)
		fmt.Fprintf(&b, "%s %d %d %x\n", p, info.Size(), info.ModTime().UnixNano(), sha256.Sum256(raw))

		return nil
	})

	return b.String()
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()

	err := filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(from, p)
		target := filepath.Join(to, rel)

		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}

		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}

		return os.WriteFile(target, raw, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Review 6: choosing a brain whose marker cannot be read never gives it
// a new id.
func TestABrainWithAMarkerThatCannotBeReadIsNotRemade(t *testing.T) {
	machine(t)

	dir := filepath.Join(t.TempDir(), "brain")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, Marker), []byte("{not json"), 0o644)

	if _, err := Choose(dir); err == nil {
		t.Error("a brain with a marker that cannot be read was chosen")
	}

	if raw, _ := os.ReadFile(filepath.Join(dir, Marker)); string(raw) != "{not json" {
		t.Errorf("its marker was replaced: %s", raw)
	}
}
