package finder

import (
	"path/filepath"
	"strings"
)

/*
 * mountedAt reports whether a storage is mounted at dir itself: on Windows
 * a drive letter's own folder (E:\), which is there only while its drive
 * is. A volume mounted into a folder is not told (the folder is taken for
 * one left behind, as before).
 */
func mountedAt(dir string) bool {
	v := filepath.VolumeName(dir)

	return v != "" && strings.EqualFold(filepath.Clean(dir), filepath.Clean(v+`\`))
}
