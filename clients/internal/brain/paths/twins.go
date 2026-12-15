package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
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
	var out []string

	for _, tw := range twinsOf(brain, copy, path, drives) {
		out = append(out, tw.path)
	}

	return out
}

/*
 * grownApart reports whether the database at copy holds anything written
 * elsewhere than in the brain (finder.Behind). Read once for each state of
 * the copy's files (reviews 11.2): the brain only ever goes on, so a copy
 * behind it stays behind until the copy itself is written, and one grown
 * apart stays so. A copy that cannot be read (half written by a backup
 * job, review 11.3) is not one, and is read again when its files change.
 */
func grownApart(copy, brain string, generation int64) bool {
	// Against which brain, as far as it was written (review 12.2).
	state := fmt.Sprintf("%s|%s|%s|%d", fileState(copy), fileState(copy+"-wal"), brain, generation)

	apartMu.Lock()
	seen, ok := apartSeen[copy]
	apartMu.Unlock()

	if ok && seen.state == state {
		return seen.apart
	}

	isBehind, err := behind(copy, brain)
	if err != nil {
		return false
	}

	apartMu.Lock()
	apartSeen[copy] = apartState{state: state, apart: !isBehind}
	apartMu.Unlock()

	return !isBehind
}

// behind is finder.Behind; tests count and break the reads.
var behind = finder.Behind

type apartState struct {
	state string
	apart bool
}

var (
	apartMu   sync.Mutex
	apartSeen = map[string]apartState{}
)

// fileState is a file's size and time of writing, "" when it is not there.
func fileState(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}

	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
}

/*
 * TwinsAhead are the twins the index knows, as while running: each one
 * written further than the brain, or grown apart from it, holds the
 * running brain back (a backup the brain holds all of never does).
 */
func TwinsAhead(brain, copy, path string) []string {
	return Twins(brain, copy, path, false)
}

type twin struct {
	path       string
	generation int64
}

/*
 * twinsOf is Twins with how far each is written. A place is one when it
 * is written further than the brain, or holds anything the brain does not
 * (grown apart: used elsewhere, whatever its count, review 10.2). One not
 * ahead whose every row the brain holds is its backup (coordinator
 * 15.12.2026: a dated folder copied each day, a backup stick), never
 * asked about and never holding the brain back. Left out besides (review
 * 8.2): a place named as a backup and a copy package copies wrote.
 */
func twinsOf(brain, copy, path string, drives bool) []twin {
	if brain == "" || copy == "" || path == "" {
		return nil
	}

	path = filepath.Clean(path)
	own, err := os.Stat(filepath.Join(path, "brain.sqlite"))
	if err != nil {
		return nil
	}

	ownID, err := store.IdentityOf(filepath.Join(path, "brain.sqlite"))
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

	var out []twin

	for _, at := range places {
		at = filepath.Clean(at)
		if seen[at] {
			continue
		}

		seen[at] = true

		if waiting[at] == copy || finder.LooksLikeABackup(at) {
			continue
		}

		if _, err := os.Lstat(filepath.Join(at, finder.CopyMarker)); err == nil {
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

		id, err := store.IdentityOf(db)
		if err != nil || id.Copy != copy {
			continue
		}

		if id.Generation > ownID.Generation || grownApart(db, filepath.Join(path, "brain.sqlite"), ownID.Generation) {
			out = append(out, twin{path: at, generation: id.Generation})
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })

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
