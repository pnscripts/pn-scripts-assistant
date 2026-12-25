//go:build windows

package subtitles

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockNow holds an exclusive lock on f until it is closed, or fails at once
// when somebody else holds one.
func lockNow(f *os.File) error {
	var o windows.Overlapped

	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &o)
}
