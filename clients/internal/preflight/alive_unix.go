//go:build !windows

package preflight

import (
	"errors"
	"syscall"
)

// processAlive is whether a process with this number exists. One that
// belongs to somebody else exists too.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}
