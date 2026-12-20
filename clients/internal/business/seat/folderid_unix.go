//go:build unix

package seat

import (
	"os"
	"strconv"
	"syscall"
)

/*
 * folderID is which folder on which file system path is: the device and
 * the inode number, empty when that cannot be read. A copy of a folder
 * (a backup put back, a snapshot, a copy somebody made) holds the same
 * files and a different folderID; the same folder renamed on its disk, or
 * reached through another path, keeps it.
 */
func folderID(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return ""
	}

	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Ino == 0 {
		return ""
	}

	return strconv.FormatUint(uint64(st.Dev), 16) + ":" + strconv.FormatUint(uint64(st.Ino), 16)
}
