package paths

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/finder"
)

/*
 * Every note of where the brain is that is replaced is kept first, for
 * KeepNotes, so that whatever changed it (the program following a moved
 * brain, a person choosing in setup, a recovery) can be undone, by the
 * window or by `pn-scripts-assistant where --undo`.
 */

// KeepNotes is how long a replaced note is kept.
const KeepNotes = 30 * 24 * time.Hour

// Kept is one replaced note.
type Kept struct {
	// File is where it is kept.
	File string `json:"-"`

	// Note is the note as it was: where and which brain.
	Path string `json:"path"`
	ID   string `json:"id"`

	// At is when it was replaced, and Why by what.
	At  time.Time `json:"at"`
	Why string    `json:"why"`
}

func historyFolder() (string, error) {
	file, err := pointerFile()
	if err != nil {
		return "", err
	}

	return filepath.Join(filepath.Dir(file), "where-before"), nil
}

// keepNote keeps a note that is about to be replaced, and lets those older
// than KeepNotes go. Best effort, like Remember: a note that cannot be
// kept does not stop the program from starting.
func keepNote(raw []byte, why string) {
	note, err := finder.ParsePointer(raw)
	if err != nil {
		return
	}

	dir, err := historyFolder()
	if err != nil || os.MkdirAll(dir, 0o700) != nil {
		return
	}

	now := time.Now().UTC()
	body, err := json.Marshal(Kept{Path: note.Path, ID: note.ID, At: now, Why: why})
	if err != nil {
		return
	}

	name := filepath.Join(dir, fmt.Sprintf("%d.json", now.UnixNano()))
	_ = finder.WriteFileAtomic(name, body, 0o600)

	pruneKept(dir, now)
}

func pruneKept(dir string, now time.Time) {
	for _, k := range readKept(dir) {
		if now.Sub(k.At) > KeepNotes {
			_ = os.Remove(k.File)
		}
	}
}

func readKept(dir string) []Kept {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var out []Kept

	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") || strings.HasPrefix(e.Name(), ".") {
			continue
		}

		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}

		var k Kept
		if json.Unmarshal(raw, &k) != nil || !filepath.IsAbs(k.Path) {
			continue
		}

		k.File = filepath.Join(dir, e.Name())
		out = append(out, k)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })

	return out
}

// History is every kept note, newest first.
func History() []Kept {
	dir, err := historyFolder()
	if err != nil {
		return nil
	}

	pruneKept(dir, time.Now())

	return readKept(dir)
}

// ErrNothingToUndo is Undo with no note kept.
var ErrNothingToUndo = errors.New("no earlier note of where the brain is was kept")

/*
 * Undo puts back the note that was replaced last. The one it replaces is
 * kept in its turn, so an undo can be undone. The brain itself is not
 * touched: only which brain this computer opens.
 */
func Undo() (Kept, error) {
	list := History()
	if len(list) == 0 {
		return Kept{}, ErrNothingToUndo
	}

	last := list[0]

	path, err := pointerFile()
	if err != nil {
		return Kept{}, err
	}

	body, err := json.Marshal(map[string]string{"path": last.Path, "id": last.ID})
	if err != nil {
		return Kept{}, err
	}

	if old, err := os.ReadFile(path); err == nil {
		keepNote(old, "undone, back to "+last.Path)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Kept{}, err
	}

	if err := finder.WriteFileAtomic(path, body, 0o600); err != nil {
		return Kept{}, err
	}

	if err := os.Remove(last.File); err != nil && !errors.Is(err, os.ErrNotExist) {
		return last, err
	}

	return last, nil
}

/*
 * NoteNeedsWriting reports whether the note of where the brain is is
 * missing, cannot be read or names a temporary folder: what a running
 * program puts right from what it has open. A note naming another real
 * place is somebody's choice and does not.
 */
func NoteNeedsWriting() bool {
	file, err := pointerFile()
	if err != nil {
		return false
	}

	if _, err := os.Stat(file); err != nil {
		if legacy, lerr := legacyPointerFile(); lerr == nil {
			if _, err := os.Stat(legacy); err == nil {
				return false
			}
		}

		return true
	}

	note, trouble := readNote()

	return note == nil || trouble != "" || finder.Temporary(note.Path)
}
