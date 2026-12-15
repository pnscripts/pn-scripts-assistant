package paths

import (
	"os"
	"path/filepath"

	"pn-scripts-assistant/internal/brain/deviceid"
	"pn-scripts-assistant/internal/brain/finder"
)

/*
 * AnotherDriveAt reports that the drive path is on is plugged in (a
 * storage mounted at its folder) and is known by its numbers to be
 * another storage than the one this computer recorded the brain on at
 * that place: a stick with the same name, empty or not, is not the
 * brain's drive (review 17.2, owner 15.12.2026: every storage has its
 * own number). Where either side has no number (a RAM disk, macOS, no
 * record) nothing is known and it says no. It leans on the storage's
 * numbers staying the same for the brain's own stick: a stick read as
 * another (a new enclosure) makes a brain copied off it wait, where it
 * was asked about before.
 */
func AnotherDriveAt(brain, path string) bool {
	if brain == "" {
		return false
	}

	drive, ok := finder.DriveOf(path)
	if !ok {
		return false
	}

	if _, err := os.Stat(drive); err != nil || !finder.MountedAt(drive) {
		return false
	}

	knownMu.Lock()
	book := readKnown()
	knownMu.Unlock()

	now := deviceOf(drive)

	/*
	 * Another only when no record of the brain at that place names the
	 * storage there and one is known to differ: a spare stick chosen at
	 * the very place has its own copy's record beside the older copy's
	 * (review 19.1).
	 */
	differs := false

	for _, k := range book {
		if k.Brain != brain || k.Device == "" || filepath.Clean(k.Path) != filepath.Clean(path) {
			continue
		}

		same, known := deviceid.Same(deviceid.Parse(k.Device), now)

		switch {
		case known && same:
			return false
		case known:
			differs = true
		}
	}

	return differs
}
