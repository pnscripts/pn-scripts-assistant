//go:build windows

package finder

import (
	"os"
	"path/filepath"
	"strings"
)

// fileKey names a folder by its path on Windows, where the walk does not
// go through links (Lstat) and a junction is not followed either.
type fileKey struct{ path string }

func keyOf(path string, _ os.FileInfo) (fileKey, bool) {
	return fileKey{path: strings.ToLower(filepath.Clean(path))}, true
}
