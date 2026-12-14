//go:build !windows

package finder

import (
	"os"

	"golang.org/x/sys/unix"
)

// lockFile holds an exclusive lock on f until unlockFile, waiting for it.
func lockFile(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX) }

func unlockFile(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_UN) }
