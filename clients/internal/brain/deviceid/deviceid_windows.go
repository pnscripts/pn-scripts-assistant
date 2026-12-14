//go:build windows

package deviceid

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procWNetGetConnection = windows.NewLazySystemDLL("mpr.dll").NewProc("WNetGetConnectionW")

// connection is the share a drive letter ("Z:") is mapped to.
func connection(letter string) (string, bool) {
	name, err := windows.UTF16PtrFromString(letter)
	if err != nil {
		return "", false
	}

	buf := make([]uint16, 1024)
	size := uint32(len(buf))

	r, _, _ := procWNetGetConnection.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 {
		return "", false
	}

	return windows.UTF16ToString(buf), true
}

// Of is the ID of the volume path is on: its GUID (\\?\Volume{…}\), its
// serial and its filesystem; a network drive by the volume's path.
func Of(path string) ID {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ID{}
	}

	root := make([]uint16, windows.MAX_PATH+1)
	if err := windows.GetVolumePathName(p, &root[0], uint32(len(root))); err != nil {
		return ID{}
	}

	var id ID

	if windows.GetDriveType(&root[0]) == windows.DRIVE_REMOTE {
		// By its server and share, never the letter it is mapped at
		// (review 6.5).
		if src := shareSource(windows.UTF16ToString(root), connection); src != "" {
			return ID{Network: true, Source: src}
		}

		return ID{}
	}

	vol := make([]uint16, 64)
	if err := windows.GetVolumeNameForVolumeMountPoint(&root[0], &vol[0], uint32(len(vol))); err == nil {
		id.Volume = windows.UTF16ToString(vol)
	}

	var serial, most, flags uint32

	fs := make([]uint16, 64)
	if err := windows.GetVolumeInformation(&root[0], nil, 0, &serial, &most, &flags, &fs[0], uint32(len(fs))); err == nil {
		id.VolumeSerial = fmt.Sprintf("%08X", serial)
		id.FSType = windows.UTF16ToString(fs)
	}

	return id
}
