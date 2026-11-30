//go:build !windows

package carryout

import (
	"io/fs"
	"os"
	"syscall"
)

// mine is whether a folder is this person's own and nobody else's to read.
func mine(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)

	return ok && int(st.Uid) == os.Getuid() && info.Mode().Perm()&0o077 == 0
}
