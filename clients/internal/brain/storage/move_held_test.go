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
