package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/inroot"

	"pn-scripts-assistant/internal/account"
)

/*
 * Settings changed by the program itself (not by the person on a page) are
 * kept as they were first, beside them, for KeepCopiesFor: a skills folder
 * followed to where it was moved is a change nobody asked for in words,
 * and it is put back by copying the kept file over the settings.
 */

// KeptFolder is the folder in a brain where those copies are kept.
const KeptFolder = "settings-before"

// KeepCopiesFor is how long a kept copy stays.
const KeepCopiesFor = 30 * 24 * time.Hour

// KeepACopy keeps the settings as they are now. Best effort: the change
// is not stopped by a copy that could not be kept, and the log says so.
func KeepACopy(root, why string) string {
	account.Guard(root)

	raw, err := os.ReadFile(Path(root))
	if err != nil {
		return ""
	}

	dir := filepath.Join(root, KeptFolder)
	if err := inroot.MkdirAll(root, dir, 0o700); err != nil {
		return ""
	}

	now := time.Now()
	name := filepath.Join(dir, fmt.Sprintf("%s %s.conf", now.Format("2006-01-02 150405"), strings.ReplaceAll(why, "/", " ")))

	if err := os.WriteFile(name, raw, 0o600); err != nil {
		return ""
	}

	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > KeepCopiesFor {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}

	return name
}
