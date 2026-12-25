//go:build !windows

package subtitles

import (
	"os"

	"golang.org/x/sys/unix"
)

// lockNow holds an exclusive lock on f until it is closed, or fails at once
// when somebody else holds one.
func lockNow(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }

// hasOneName is whether an open file has no other name on the disk.
func hasOneName(f *os.File) bool {
	var held unix.Stat_t

	return unix.Fstat(int(f.Fd()), &held) == nil && held.Nlink == 1
}
