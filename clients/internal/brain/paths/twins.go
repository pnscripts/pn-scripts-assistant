package paths

import (
	"os"
	"path/filepath"
	"sort"
	"time"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * WhyTwin is two places holding the same brain with the same copy number
 * at the same time (coordinator 14.12.2026 (a)): its folder copied by
 * hand, its drive cloned and both plugged in. Their numbers cannot tell
 * which one is the brain, so neither is opened or written by itself.
 */
const WhyTwin = "twin"

// TwinLook is the most a start spends looking on the drives for a twin.
const TwinLook = 400 * time.Millisecond

/*
 * Twins are the other places where the brain numbered brain, copy number
 * copy, is now: a folder with its marker and that copy number, not the
 * very files at path seen by another way (a link, a drive mounted twice),
 * and not one a person already chose to be given a number of its own.
 *
 * Looked for in what this computer saw (the index of its looks and of the
 * drives plugged in), and, with drives, two folders down on each drive
 * plugged in now: a marker read, and a copy number for a marker that
 * names the brain. Nothing is written.
 */
func Twins(brain, copy, path string, drives bool) []string {
	if brain == "" || copy == "" || path == "" {
		return nil
	}

	path = filepath.Clean(path)
	own, err := os.Stat(filepath.Join(path, "brain.sqlite"))
	if err != nil {
		return nil
	}

	var places []string

	for _, b := range finder.LoadIndex().Brains {
		if b.ID == brain {
			places = append(places, b.Path)
		}
	}

	// Where this computer last knew the brain: its note, the copies it
	// knows of it, the notes kept from before.
	if note, _ := readNote(); note != nil && note.ID == brain {
		places = append(places, note.Path)
	}

	knownMu.Lock()
	book := readBook()
	knownMu.Unlock()

	for _, k := range book.Brains {
		if k.Brain == brain {
			places = append(places, k.Path)
		}
	}

	for _, k := range History() {
		if k.ID == brain {
			places = append(places, k.Path)
		}
	}

	if drives {
		// Bounded: a network share with many folders must not hold a start.
		until := time.Now().Add(TwinLook)

		for _, d := range mounts() {
			if time.Now().After(until) {
				break
			}

			places = append(places, d)

			for _, one := range subfolders(d) {
				places = append(places, one)
				places = append(places, subfolders(one)...)
			}
		}
	}

	waiting := book.NewCopy

	seen := map[string]bool{path: true}

	var out []string

	for _, at := range places {
		at = filepath.Clean(at)
		if seen[at] {
			continue
		}

		seen[at] = true

		if waiting[at] == copy {
			continue
		}

		raw, err := os.ReadFile(filepath.Join(at, Marker))
		if err != nil {
			continue
		}

		mark, err := finder.ParseMarker(raw)
		if err != nil || mark.ID != brain {
			continue
		}

		db := filepath.Join(at, "brain.sqlite")

		info, err := os.Stat(db)
		if err != nil || os.SameFile(own, info) {
			continue
		}

		if id, err := store.IdentityOf(db); err == nil && id.Copy == copy {
			out = append(out, at)
		}
	}

	sort.Strings(out)

	return out
}

// subfolders are the folders directly in dir, but not the hidden ones.
func subfolders(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var out []string

	for _, e := range entries {
		if name := e.Name(); len(name) > 0 && name[0] != '.' && (e.IsDir() || e.Type()&os.ModeSymlink != 0) {
			out = append(out, filepath.Join(dir, name))
		}
	}

	return out
}
