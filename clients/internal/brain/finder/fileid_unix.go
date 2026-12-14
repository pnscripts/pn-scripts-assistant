//go:build !windows

package finder

import (
	"os"
	"syscall"
)

// fileKey names a folder by what it is rather than by how it was reached.
type fileKey struct{ dev, ino uint64 }

func keyOf(_ string, info os.FileInfo) (fileKey, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileKey{}, false
	}

	return fileKey{dev: uint64(st.Dev), ino: uint64(st.Ino)}, true //nolint:unconvert // differs by system
}
