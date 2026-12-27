package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Review 17.1 and 18.1: what the caller holds is let go only once every
// file is copied and read back and the original emptied but for its lock.
func TestMoveHeldLetsGoOnlyAfterTheCopyIsChecked(t *testing.T) {
	from := filepath.Join(t.TempDir(), "brain")
	to := filepath.Join(t.TempDir(), "moved")

	os.MkdirAll(from, 0o700)
	os.WriteFile(filepath.Join(from, ".brain-root.json"), []byte(`{"id":"1"}`), 0o600)
	os.WriteFile(filepath.Join(from, "brain.sqlite"), []byte("data"), 0o600)
	os.WriteFile(filepath.Join(from, RunningLock), []byte("127.0.0.1:1"), 0o600)

	called := 0

	rep, err := MoveHeld(from, to, false, nil, func() error {
		called++

		// Emptied while still held (review 18.1): only the lock is left.
		if _, err := os.Stat(filepath.Join(from, "brain.sqlite")); err == nil {
			t.Error("let go while the original still held the brain")
		}

		if _, err := os.Stat(filepath.Join(from, RunningLock)); err != nil {
			t.Error("the lock was removed before it was let go")
		}

		if raw, err := os.ReadFile(filepath.Join(to, "brain.sqlite")); err != nil || string(raw) != "data" {
			t.Errorf("let go before the copy was whole: %q %v", raw, err)
		}

		return nil
	})
	if err != nil || called != 1 || rep.Verified != 2 {
		t.Fatalf("err %v, called %d, verified %d", err, called, rep.Verified)
	}

	if _, err := os.Stat(filepath.Join(to, RunningLock)); err == nil {
		t.Error("the running lock was carried along")
	}

	if _, err := os.Stat(from); err == nil {
		t.Error("the original is still there")
	}
}

// A power cut while the original goes finds the new place written down
// already (second review of 2.0.8): noted with the copy whole and read back,
// and with every file of the original still there.
func TestTheNewPlaceIsNotedBeforeTheOriginalGoes(t *testing.T) {
	from, to := seed(t), filepath.Join(t.TempDir(), "moved")

	files, _, err := inventory(from)
	if err != nil {
		t.Fatal(err)
	}

	noted := 0

	if _, err := MoveNoted(from, to, false, nil, func() {
		noted++

		for _, rel := range files {
			for _, root := range []string{from, to} {
				if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
					t.Errorf("noted without %s", filepath.Join(root, rel))
				}
			}
		}
	}, nil); err != nil || noted != 1 {
		t.Fatalf("noted %d times: %v", noted, err)
	}
}

// Why a move is refused is told apart, and asking changes nothing.
func TestCanMoveSaysWhy(t *testing.T) {
	from := seed(t)
	empty, taken := filepath.Join(t.TempDir(), "new"), t.TempDir()

	os.WriteFile(filepath.Join(taken, "brain.sqlite"), []byte("mine"), 0o600)

	for to, want := range map[string]error{empty: nil, taken: ErrInTheWay, filepath.Join(from, "in"): ErrIntoItself} {
		if err := CanMove(from, to); !errors.Is(err, want) || (want == nil) != (err == nil) {
			t.Errorf("%s: %v, want %v", to, err, want)
		}
	}

	if _, err := os.Stat(empty); err == nil {
		t.Error("the new folder was made")
	}

	if _, err := os.Stat(filepath.Join(from, marker)); err != nil {
		t.Error(err)
	}
}

// Two brains moved to one folder at the same time: the second is refused,
// and what it takes back is only its own (third review of 2.0.8).
func TestAnotherBrainThatCameMeanwhileIsNotTouched(t *testing.T) {
	first, second, to := seed(t), seed(t), filepath.Join(t.TempDir(), "both")

	os.WriteFile(filepath.Join(second, "brain.sqlite"), []byte("second"), 0o600)
	os.WriteFile(filepath.Join(first, ".aaa"), []byte("only in the first"), 0o600)

	came := false

	// The first has copied one file that the second has not.
	_, err := Move(first, to, false, func(string, int, int) {
		if !came {
			came = true

			if _, err := Move(second, to, false, nil); err != nil {
				t.Fatal(err)
			}
		}
	})
	if err == nil {
		t.Error("both were moved")
	}

	if raw, _ := os.ReadFile(filepath.Join(to, "brain.sqlite")); string(raw) != "second" {
		t.Errorf("the second brain is %d bytes", len(raw))
	}

	if raw, _ := os.ReadFile(filepath.Join(first, "brain.sqlite")); len(raw) != 20000 {
		t.Errorf("the first brain is %d bytes", len(raw))
	}

	if _, err := os.Stat(filepath.Join(to, ".aaa")); err == nil {
		t.Error("a copy of the first was left")
	}
}

// The room is asked of the disk the folder is on, a small one too, and
// through a link of the one it leads to.
func TestTheRoomIsAskedWhereTheFolderWillBe(t *testing.T) {
	from, disk, at := seed(t), t.TempDir(), filepath.Join(t.TempDir(), "disk")
	link(t, disk, at)

	defer func(was func(string) (uint64, uint64, error)) { spaceIn = was }(spaceIn)

	asked := ""
	spaceIn = func(dir string) (uint64, uint64, error) {
		asked = dir

		return 1 << 20, 0, nil
	}

	if err := CanMove(from, filepath.Join(at, "a", "Brain")); !errors.Is(err, ErrNoRoom) || asked != at {
		t.Errorf("asked of %s: %v", asked, err)
	}
}

// A folder marked as a copy is never opened as a brain, so none is put there.
func TestAFolderMarkedAsACopyIsRefused(t *testing.T) {
	from, to := seed(t), t.TempDir()
	os.WriteFile(filepath.Join(to, ".brain-copy.json"), []byte("{}"), 0o600)

	if err := CanMove(from, to); !errors.Is(err, ErrInTheWay) {
		t.Error(err)
	}
}

// Some network disks do not say their size, which is not the same as full.
func TestADiskThatDoesNotSayItsSizeIsNotFull(t *testing.T) {
	defer func(was func(string) (uint64, uint64, error)) { spaceIn = was }(spaceIn)

	spaceIn = func(string) (uint64, uint64, error) { return 0, 0, nil }

	if err := CanMove(seed(t), filepath.Join(t.TempDir(), "new")); err != nil {
		t.Error(err)
	}
}
