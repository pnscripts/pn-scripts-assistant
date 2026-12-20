//go:build windows

package seat

import (
	"strconv"
	"syscall"
)

/*
 * folderID is which folder on which volume path is: the volume's serial
 * number and the folder's file index, empty when that cannot be read. A
 * copy of a folder (a backup put back, a snapshot, a copy somebody made)
 * holds the same files and a different folderID; the same folder renamed
 * on its volume, or reached through another drive letter, keeps it.
 */
func folderID(path string) string {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}

	h, err := syscall.CreateFile(name, 0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)

	var d syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &d); err != nil {
		return ""
	}

	if d.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 || (d.FileIndexHigh == 0 && d.FileIndexLow == 0) {
		return ""
	}

	return strconv.FormatUint(uint64(d.VolumeSerialNumber), 16) + ":" +
		strconv.FormatUint(uint64(d.FileIndexHigh)<<32|uint64(d.FileIndexLow), 16)
}
