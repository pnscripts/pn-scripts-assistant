package storage

import (
	"os"
	"path/filepath"
	"testing"
)

/*
 * A test is shown no drive of the computer it runs on (a fault found on
 * 14.12.2026: listing the drives wrote and removed a small file at the top
 * of every one of them, and setup then made and removed a folder there, on
 * whatever was plugged into the computer the tests ran on).
 */
func TestATestIsShownNoDriveOfTheComputer(t *testing.T) {
	t.Setenv(TestDrivesEnv, "")

	drives, err := Drives("/")
	if err != nil {
		t.Fatal(err)
	}

	if len(drives) != 0 {
		t.Fatalf("a test that named no drive was shown %d of the computer's: %+v", len(drives), drives)
	}
}

// The drives a test names are the ones listed, and those are the only
// places the question "can it be written" is tried.
func TestATestIsShownTheDrivesItNames(t *testing.T) {
	drive := t.TempDir()

	if total, _, err := SpaceOn(drive); err != nil || total < MinimumUsableBytes {
		t.Skipf("the temporary folder is on a filesystem too small to be offered (%d bytes)", total)
	}

	t.Setenv(TestDrivesEnv, drive)

	drives, err := Drives(drive)
	if err != nil {
		t.Fatal(err)
	}

	if len(drives) != 1 || drives[0].MountPoint != drive || !drives[0].Current || !drives[0].Writable {
		t.Fatalf("the drive the test named is listed as %+v", drives)
	}

	if left, _ := os.ReadDir(drive); len(left) != 0 {
		t.Errorf("the question left %d files on the drive: %s", len(left), filepath.Join(drive, left[0].Name()))
	}
}
