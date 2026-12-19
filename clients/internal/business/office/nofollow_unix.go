//go:build unix

package office

import (
	"errors"
	"syscall"
)

// noFollow makes an open refuse a link in the last part of its path.
const noFollow = syscall.O_NOFOLLOW

// isLinkError is whether an open failed because the file is a link.
func isLinkError(err error) bool {
	// ELOOP on Linux and macOS, EMLINK on FreeBSD.
	return errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.EMLINK)
}
