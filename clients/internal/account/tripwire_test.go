package account

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

/*
 * The move (away.go) is one wall between a test and the account: a test
 * reads its folders from here and gets scratch ones. The tripwire is the
 * second: whatever a path was made from (a constant, a variable nobody
 * moved, a folder a test found by looking around), a test binary refuses
 * to write under the account's real home and on the drives plugged into
 * the computer, which is where a person's brain may be.
 *
 * Asked with paths only: nothing here writes, so a tripwire that does not
 * hold fails this test without touching the account.
 */
func TestATestMayNotWriteIntoTheAccountOrItsDrives(t *testing.T) {
	real := listedHome(t)

	for _, path := range []string{
		filepath.Join(real, ".config", "pn-scripts-assistant", "last-root.json"),
		filepath.Join(real, ".local", "share", "pn-scripts-assistant", "brain.sqlite"),
		filepath.Join(real, ".cache", "pn-scripts-assistant", "found.json"),
		filepath.Join(real, "Brains", "Brain", ".brain-root.json"),
		filepath.Join(real, "a-folder-nobody-made", "x"),
		real,
		"/run/media/someone/STICK/Brain/brain.sqlite",
		"/media/someone/DISK/x",
		"/mnt/backup/x",
	} {
		if err := Refused(path); !errors.Is(err, ErrTheAccounts) {
			t.Errorf("a test may write %s: %v", path, err)
		}
	}

	scratch, _ := InATest()

	home, err := Home()
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		filepath.Join(t.TempDir(), "brain", "brain.sqlite"),
		filepath.Join(home, ".config", "pn-scripts-assistant", "last-root.json"),
		filepath.Join(scratch, "x"),
		filepath.Join(os.TempDir(), "pn-scripts-assistant-update", "x"),
	} {
		if err := Refused(path); err != nil {
			t.Errorf("a test may not write its own %s: %v", path, err)
		}
	}
}

// A way round through a link in a test's own folder still ends in the
// account, and is refused as the account.
func TestALinkIntoTheAccountIsTheAccount(t *testing.T) {
	real := listedHome(t)

	dir := t.TempDir()
	link := filepath.Join(dir, "elsewhere")

	if err := os.Symlink(real, link); err != nil {
		t.Skip("links cannot be made here:", err)
	}

	for _, path := range []string{
		filepath.Join(link, ".config", "pn-scripts-assistant", "last-root.json"),
		filepath.Join(link, "not-there-yet", "deeper", "x"),
	} {
		if err := Refused(path); !errors.Is(err, ErrTheAccounts) {
			t.Errorf("through a link a test may write %s: %v", path, err)
		}
	}

	// A relative path is the folder the test runs in, which is its own.
	if err := Refused("testdata-out"); err != nil {
		t.Errorf("a relative path was refused: %v", err)
	}
}

// Guard is the tripwire's loud form: a writer that meets the account
// stops the test binary, so a write whose error is ignored is not silent.
func TestGuardStopsAWriteIntoTheAccount(t *testing.T) {
	real := listedHome(t)

	stopped := func(path string) (err error) {
		defer func() {
			if r := recover(); r != nil {
				err, _ = r.(error)
				if err == nil {
					err = errors.New("stopped without an error")
				}
			}
		}()

		Guard(path)

		return nil
	}

	if err := stopped(filepath.Join(real, ".config", "pn-scripts-assistant", "last-root.json")); !errors.Is(err, ErrTheAccounts) {
		t.Errorf("a write into the account's settings went on: %v", err)
	}

	if err := stopped(filepath.Join(t.TempDir(), "x")); err != nil {
		t.Errorf("a test's own write was stopped: %v", err)
	}
}

// Review 8.4: on Windows a stick is a drive letter, not a folder: every
// letter but the system's is a drive plugged in, and so is a share.
func TestOnWindowsEveryOtherLetterIsADrive(t *testing.T) {
	for path, want := range map[string]bool{
		`E:\Brain\brain.sqlite`:     true,
		`f:\x`:                      true,
		`\\server\share\Brain`:      true,
		`C:\Users\you\Brain`:        false,
		`c:\Users\you\Brain`:        false,
		`C:\Users\you\AppData\Temp`: false,
	} {
		if got := onAnotherLetter(path, "C:"); got != want {
			t.Errorf("%s on another drive: %v, want %v", path, got, want)
		}
	}
}
