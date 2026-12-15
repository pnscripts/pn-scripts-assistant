//go:build !windows

package finder

import (
	"path/filepath"
	"syscall"
)

/*
 * mountedAt reports whether a storage is mounted at dir itself: dir is on
 * another filesystem than the folder it is in. The folder a drive leaves
 * behind when it is unmounted is on the filesystem around it.
 */
func mountedAt(dir string) bool {
	var here, around syscall.Stat_t

	dir = filepath.Clean(dir)

	if syscall.Lstat(dir, &here) != nil || syscall.Lstat(filepath.Dir(dir), &around) != nil {
		return false
	}

	return here.Dev != around.Dev
}
