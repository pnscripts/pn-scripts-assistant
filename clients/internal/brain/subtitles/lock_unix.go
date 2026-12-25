//go:build !windows

package subtitles

import (
	"os"

	"golang.org/x/sys/unix"
)

// lockNow holds an exclusive lock on f until it is closed, or fails at once
// when somebody else holds one.
func lockNow(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
