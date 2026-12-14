//go:build windows

package finder

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockFile holds an exclusive lock on f until unlockFile, waiting for it.
func lockFile(f *os.File) error {
	var o windows.Overlapped

	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &o)
}

func unlockFile(f *os.File) error {
	var o windows.Overlapped

	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &o)
}
