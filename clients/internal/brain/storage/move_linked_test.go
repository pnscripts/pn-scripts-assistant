package storage

import (
	"os"
	"path/filepath"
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

	for name, c := range map[string][2]string{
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
