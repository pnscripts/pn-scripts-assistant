package storage

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// secondName gives a folder another name that is no link: a junction on
// Windows, a mount elsewhere (in a copy of this test with its own mounts).
func secondName(t *testing.T, folder, at string) {
	t.Helper()

	var made *exec.Cmd

	switch {
	case runtime.GOOS == "windows":
		made = exec.Command("cmd", "/c", "mklink", "/J", at, folder)
	case os.Getenv("PN_OWN_MOUNTS") != "":
		os.Mkdir(at, 0o755)
		made = exec.Command("mount", "--bind", folder, at)
	default:
		t.Fatal("no own mounts")
	}

	if said, err := made.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, said)
	}

	t.Cleanup(func() {
		if runtime.GOOS == "windows" {
			_ = os.Remove(at)
		} else {
			_ = exec.Command("umount", at).Run()
		}
	})
}

// A folder of the brain can have a name with nothing of the brain above it.
// A move there copied the brain into itself and removed both (third review
// of 2.0.8).
func TestAMoveIntoAFolderOfTheBrainUnderAnotherNameIsRefused(t *testing.T) {
	if runtime.GOOS != "windows" && os.Getenv("PN_OWN_MOUNTS") == "" {
		if err := exec.Command("unshare", "-rm", "true").Run(); err != nil {
			t.Skip("no mounts of its own here: ", err)
		}

		again := exec.Command("unshare", "-rm", os.Args[0], "-test.run", "^"+t.Name()+"$")
		again.Env = append(os.Environ(), "PN_OWN_MOUNTS=1")

		if said, err := again.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, said)
		}

		return
	}

	from, at := seed(t), filepath.Join(t.TempDir(), "elsewhere")
	secondName(t, filepath.Join(from, "backups"), at)

	if err := CanMove(from, filepath.Join(at, "new")); err == nil {
		t.Error("it may be chosen")
	}

	if rep, err := Move(from, filepath.Join(at, "new"), false, nil); err == nil {
		t.Errorf("moved: %+v", rep)
	}

	if raw, err := os.ReadFile(filepath.Join(from, "brain.sqlite")); err != nil || len(raw) != 20000 {
		t.Errorf("the brain is gone: %v", err)
	}
}

// A junction is a link too, though Windows does not call it one: leading out
// of the brain it is refused before anything is copied, and a coding task's
// own do not stop a move (fourth review of 2.0.8).
func TestAJunctionOutOfTheBrainIsRefusedInAdvance(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows' own")
	}

	from, elsewhere := seed(t), t.TempDir()
	os.WriteFile(filepath.Join(elsewhere, "hers.txt"), []byte("hers"), 0o600)

	files := filepath.Join(from, "code", "work", "7", "files")
	os.MkdirAll(files, 0o755)
	secondName(t, elsewhere, filepath.Join(files, "node_modules"))

	if err := CanMove(from, filepath.Join(t.TempDir(), "new")); err != nil {
		t.Errorf("a coding task's junction: %v", err)
	}

	secondName(t, elsewhere, filepath.Join(from, "more"))

	if err := CanMove(from, filepath.Join(t.TempDir(), "new")); !errors.Is(err, ErrLeadsOut) {
		t.Errorf("%v", err)
	}

	os.Remove(filepath.Join(from, "more"))

	if _, err := Move(from, filepath.Join(t.TempDir(), "new"), false, nil); err != nil {
		t.Error(err)
	}

	if raw, _ := os.ReadFile(filepath.Join(elsewhere, "hers.txt")); string(raw) != "hers" {
		t.Error("what the junction leads to was removed")
	}
}
