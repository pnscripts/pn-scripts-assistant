package finder

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"pn-scripts-assistant/internal/account"
)

/*
 * Temporary reports whether a path is in a place the system empties by
 * itself, or that only a test makes: the system's temporary folder, /tmp,
 * /var/tmp, /dev/shm, the session's run folder. A brain there is a test's
 * or a scratch run's, never the one a person keeps, and a note naming one
 * is not believed (the fault of 08.12.2026).
 */
func Temporary(path string) bool {
	path = filepath.Clean(path)

	for _, base := range TemporaryBases() {
		if base != "" && within(path, base) {
			return true
		}
	}

	return false
}

/*
 * TemporaryBases is every folder Temporary means, resolved through links
 * as well as written, so /tmp and a /private/tmp it points at both count.
 *
 * A variable for tests, whose own folders are all temporary: a test of
 * what happens to a brain a person keeps names its own bases.
 */
var TemporaryBases = systemTemporaryBases

func systemTemporaryBases() []string {
	bases := []string{os.TempDir()}

	if runtime.GOOS != "windows" {
		bases = append(bases, "/tmp", "/var/tmp", "/dev/shm")
	}

	if run := account.Env("XDG_RUNTIME_DIR"); run != "" {
		bases = append(bases, run)
	}

	for _, b := range append([]string{}, bases...) {
		if real, err := filepath.EvalSymlinks(b); err == nil && real != b {
			bases = append(bases, real)
		}
	}

	return bases
}

/*
 * InTrash reports whether a path is inside a desktop's trash: a brain
 * there was thrown away by somebody, so it is listed and never opened by
 * itself.
 */
func InTrash(path string) bool {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")

	for i, p := range parts {
		switch {
		case p == "Trash" && i > 0 && parts[i-1] == "share":
			return true
		case strings.HasPrefix(p, ".Trash"):
			return true
		case strings.EqualFold(p, "$Recycle.Bin"):
			return true
		}
	}

	return false
}

/*
 * LooksLikeABackup reports whether a folder's name says it is a backup or
 * an old copy somebody made by hand: of two folders holding the same
 * brain with the same contents, the other one is the brain.
 *
 * The brain's own folder counts with every word (data.bak, brain-old); a
 * folder on the way to it only when it plainly says backup or copy, and
 * never a drive's own folder: a drive labelled Backup, or a brain kept in
 * ~/old, is still the person's brain (review 2.2).
 */
func LooksLikeABackup(path string) bool {
	path = filepath.Clean(path)

	if namedAsBackup(filepath.Base(path), backupWords) {
		return true
	}

	from := ""
	if drive, ok := DriveOf(path); ok {
		from = drive
	}

	for dir := filepath.Dir(path); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if from != "" && !within(dir, from) || dir == from {
			break
		}

		if namedAsBackup(filepath.Base(dir), plainBackupWords) {
			return true
		}
	}

	return false
}

var (
	backupWords      = []string{"backup", "backups", "back-up", "bak", "copy", "copies", "old", "архив", "копие", "резерв"}
	plainBackupWords = []string{"backup", "backups", "back-up", "bak", "copies", "архив", "резерв"}
)

func namedAsBackup(name string, words []string) bool {
	low := strings.ToLower(name)

	for _, word := range words {
		if low == word || strings.HasSuffix(low, "."+word) || strings.HasSuffix(low, "-"+word) ||
			strings.HasSuffix(low, "_"+word) || strings.HasPrefix(low, word+"-") || strings.HasPrefix(low, word+"_") ||
			strings.HasPrefix(low, word+" ") || strings.HasSuffix(low, " "+word) {
			return true
		}
	}

	return false
}

// within reports whether path is base or inside it.
func within(path, base string) bool {
	base = filepath.Clean(base)
	if path == base {
		return true
	}

	rel, err := filepath.Rel(base, path)

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
