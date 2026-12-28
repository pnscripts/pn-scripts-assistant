package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func link(t *testing.T, to, at string) {
	t.Helper()

	if err := os.Symlink(to, at); err != nil {
		t.Skip("no links here: ", err)
	}
}

// Review of 2.0.8: through a link the folder looked empty, so nothing was
// copied, nothing failed the check, and the real folder was emptied.
func TestABrainBehindALinkIsMovedWhole(t *testing.T) {
	real := seed(t)
	at := filepath.Join(t.TempDir(), "data")
	link(t, real, at)

	to := filepath.Join(t.TempDir(), "moved")

	rep, err := MoveHeld(at, to, false, nil, func() error { return nil })
	if err != nil || rep.Files != 4 || rep.Verified != 4 {
		t.Fatalf("%+v %v", rep, err)
	}

	if _, err := os.Stat(filepath.Join(to, "brain.sqlite")); err != nil {
		t.Error(err)
	}

	for _, gone := range []string{at, real} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Errorf("%s is still there (%v)", gone, err)
		}
	}
}

// The same folder under another name, a folder inside it, and one whose
// copies would land inside it: refused, and nothing is touched.
func TestAMoveIntoItselfIsSeenThroughLinks(t *testing.T) {
	from := seed(t)
	at := filepath.Join(t.TempDir(), "data")
	link(t, from, at)

	parent := t.TempDir()
	nested := filepath.Join(parent, "backups")

	if err := os.Rename(seed(t), nested); err != nil {
		t.Fatal(err)
	}

	// A folder of the brain that has the brain's own path in it, and one whose
	// place in the new folder is a link back.
	deep := filepath.Join(t.TempDir(), "a", "b")
	os.MkdirAll(filepath.Dir(deep), 0o755)

	if err := os.Rename(seed(t), deep); err != nil {
		t.Fatal(err)
	}

	os.MkdirAll(filepath.Join(deep, "a", "b"), 0o755)
	os.WriteFile(filepath.Join(deep, "a", "b", "memory"), []byte("m"), 0o600)

	back, linkedBack := seed(t), t.TempDir()
	os.MkdirAll(filepath.Join(back, "y"), 0o755)
	link(t, filepath.Join(back, "y"), filepath.Join(linkedBack, "backups"))

	// The same file under two names: writing the copy would empty it.
	twice, other := seed(t), t.TempDir()
	if err := os.Link(filepath.Join(twice, "brain.sqlite"), filepath.Join(other, "brain.sqlite")); err != nil {
		t.Skip("no second names here: ", err)
	}

	for name, c := range map[string][2]string{
		"deep inside":       {deep, filepath.Dir(filepath.Dir(deep))},
		"linked back":       {back, linkedBack},
		"one file, twice":   {twice, other},
		"itself":            {from, at},
		"inside":            {from, filepath.Join(at, "new", "Brain")},
		"inside, linked":    {at, filepath.Join(from, "Brain")},
		"a part lands back": {nested, parent},
	} {
		if rep, err := MoveHeld(c[0], c[1], false, nil, func() error { return nil }); err == nil {
			t.Errorf("%s: moved, %+v", name, rep)
		}

		if raw, err := os.ReadFile(filepath.Join(c[0], "brain.sqlite")); err != nil || len(raw) != 20000 {
			t.Errorf("%s: the brain is gone: %v", name, err)
		}
	}
}

// A folder that is not a brain is not taken for one that is empty.
func TestAFolderWithoutABrainIsNotMoved(t *testing.T) {
	from := t.TempDir()
	os.WriteFile(filepath.Join(from, "photo.jpg"), []byte("mine"), 0o600)

	if _, err := Move(from, filepath.Join(t.TempDir(), "moved"), false, nil); err == nil {
		t.Error("moved")
	}

	if _, err := os.Stat(filepath.Join(from, "photo.jpg")); err != nil {
		t.Error(err)
	}
}

// A link inside the brain is not carried, so the brain is not moved away
// from it: its database could be what is behind it.
func TestABrainWithALinkInsideIsNotEmptied(t *testing.T) {
	from, disk := seed(t), t.TempDir()

	if err := os.Rename(filepath.Join(from, "brain.sqlite"), filepath.Join(disk, "brain.sqlite")); err != nil {
		t.Fatal(err)
	}

	link(t, filepath.Join(disk, "brain.sqlite"), filepath.Join(from, "brain.sqlite"))

	to := filepath.Join(t.TempDir(), "moved")

	if _, err := MoveHeld(from, to, false, nil, func() error { return nil }); err == nil || !strings.Contains(err.Error(), "brain.sqlite") {
		t.Errorf("%v", err)
	}

	// Nor copied without it, as if it were whole.
	if _, err := Move(from, to, true, nil); err == nil {
		t.Error("copied without its database")
	}

	if _, err := os.Stat(filepath.Join(from, "brain.sqlite")); err != nil {
		t.Error(err)
	}

	if _, err := os.Stat(to); err == nil {
		t.Error("something was copied")
	}
}

// One that leads to another place in the brain is made again there.
func TestALinkWithinTheBrainGoesWithIt(t *testing.T) {
	from := seed(t)
	link(t, filepath.Join("backups", "dump.json"), filepath.Join(from, "last"))

	to := filepath.Join(t.TempDir(), "moved")

	if _, err := Move(from, to, false, nil); err != nil {
		t.Fatal(err)
	}

	if raw, err := os.ReadFile(filepath.Join(to, "last")); err != nil || len(raw) != 3000 {
		t.Errorf("%d bytes, %v", len(raw), err)
	}
}

// Nothing in the chosen folder is written over: a file of its person's, or a
// link that leads back into the brain (review of 2.0.8).
func TestAMoveWritesOverNothing(t *testing.T) {
	for name, there := range map[string]func(from, at string){
		"a person's file": func(_, at string) { os.WriteFile(at, []byte("mine"), 0o600) },
		"a link back":     func(from, at string) { link(t, filepath.Join(from, "backups", "dump.json"), at) },
		"a dangling one":  func(from, at string) { link(t, filepath.Join(from, "new"), at) },
	} {
		from, to := seed(t), t.TempDir()
		there(from, filepath.Join(to, "brain.conf"))

		if _, err := Move(from, to, false, nil); err == nil || !strings.Contains(err.Error(), "brain.conf") {
			t.Errorf("%s: %v", name, err)
		}

		if raw, err := os.ReadFile(filepath.Join(from, "backups", "dump.json")); err != nil || len(raw) != 3000 {
			t.Errorf("%s: the brain lost %d bytes (%v)", name, 3000-len(raw), err)
		}

		if entries, _ := os.ReadDir(to); len(entries) != 1 {
			t.Errorf("%s: %d in the folder", name, len(entries))
		}
	}
}

// A coding task cut short leaves links to its project in its working copy,
// which are made again for the next task. They do not hold the brain here.
func TestAWorkingCopysLinksDoNotStopAMove(t *testing.T) {
	from, project := seed(t), t.TempDir()
	files := filepath.Join(from, "code", "work", "7", "files")
	os.MkdirAll(files, 0o755)
	link(t, project, filepath.Join(files, "node_modules"))

	if _, err := Move(from, filepath.Join(t.TempDir(), "moved"), false, nil); err != nil {
		t.Error(err)
	}

	if _, err := os.Stat(project); err != nil {
		t.Error(err)
	}
}

// Cut short, a move takes back what it copied and leaves what was there.
func TestAMoveCutShortTakesBackItsCopies(t *testing.T) {
	from, to := seed(t), t.TempDir()
	os.MkdirAll(filepath.Join(to, "backups"), 0o755)
	os.WriteFile(filepath.Join(to, "mine.txt"), []byte("mine"), 0o600)

	os.MkdirAll(filepath.Join(from, "zz"), 0o755)

	locked := filepath.Join(from, "zz", "locked")
	os.WriteFile(locked, []byte("x"), 0o000)

	if _, err := os.ReadFile(locked); err == nil {
		t.Skip("everything can be read here")
	}

	if _, err := Move(from, to, false, nil); err == nil {
		t.Fatal("moved")
	}

	var left []string

	filepath.WalkDir(to, func(path string, _ os.DirEntry, _ error) error {
		left = append(left, filepath.Base(path))

		return nil
	})

	if got := strings.Join(left[1:], " "); got != "backups mine.txt" {
		t.Errorf("left: %s", got)
	}
}
