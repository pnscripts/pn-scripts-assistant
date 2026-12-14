//go:build windows

package deviceid

import (
	"fmt"

	"golang.org/x/sys/windows"
)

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
		id.Network, id.Source = true, windows.UTF16ToString(root)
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
