package paths

import (
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Review 19.1: a spare stick cloned from the brain's and chosen at the
 * very place (its own copy number since) is the brain's drive, though
 * the record of the older copy there names the first stick. Another
 * stick only when no record of the brain at that place names the
 * storage mounted there.
 */
func TestTheChosenSpareStickIsTheBrainsDrive(t *testing.T) {
	machine(t)

	base := t.TempDir()
	withDrives(t, base)

	drive := filepath.Join(base, "STICK")
	os.MkdirAll(drive, 0o700)

	was := finder.MountedAt
	finder.MountedAt = func(dir string) bool { return filepath.Clean(dir) == drive }
	t.Cleanup(func() { finder.MountedAt = was })

	at := filepath.Join(drive, "Brain")

	if err := RecordKnown(brainA, store.Identity{Copy: "c1", Generation: 4}, stick, at); err != nil {
		t.Fatal(err)
	}

	if err := RecordKnown(brainA, store.Identity{Copy: "c2", Generation: 6}, clone, at); err != nil {
		t.Fatal(err)
	}

	onDevice(t, drive, clone)

	if AnotherDriveAt(brainA, at) {
		t.Error("the chosen spare stick was taken for another stick")
	}

	onDevice(t, drive, otherStick)

	if !AnotherDriveAt(brainA, at) {
		t.Error("a stick no record names was taken for the brain's drive")
	}
}
