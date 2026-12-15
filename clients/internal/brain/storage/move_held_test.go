package storage

import (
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
