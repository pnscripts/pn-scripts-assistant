package codeagent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

/*
 * Accepting what the agent did, and taking it back.
 *
 * Accepting writes exactly the files the screen showed into the person's
 * folder, through os.Root so that no path leads out of it, and only when
 * each is still as it was when the copy was made: a file somebody changed
 * there meanwhile would otherwise be written over without anybody having
 * seen it. What each file held before is kept in the assistant's own
 * folder, with what it holds after, so that Undo can put it back, and
 * refuses a file that was changed again since.
 */

// Kept is one accepted change, as it is kept.
type Kept struct {
	ID      string     `json:"id"`
	Folder  string     `json:"folder"`
	Task    string     `json:"task"`
	Summary string     `json:"summary,omitempty"`
	At      time.Time  `json:"at"`
	Files   []KeptFile `json:"files"`
	Undone  *time.Time `json:"undone,omitempty"`

	// Model is the label of the model that did it.
	Model string `json:"model,omitempty"`
}

// KeptFile is one file of an accepted change.
type KeptFile struct {
	Path   string      `json:"path"`
	Status string      `json:"status"`
	Before string      `json:"before,omitempty"` // hash of what it held, empty when added
	After  string      `json:"after,omitempty"`  // hash of what it holds, empty when removed
	Copy   string      `json:"copy,omitempty"`   // the kept copy's name, in the change's folder
	Mode   fs.FileMode `json:"mode"`
}

// ErrMoved is a file changed in the folder since the copy, or since the
// change was accepted.
var ErrMoved = errors.New("changed in the folder since")

// ErrNotShown is a file of the copy that is not what was shown any more.
var ErrNotShown = errors.New("the working copy changed after it was shown; look at the changes again")

// MovedError names the files.
type MovedError struct{ Paths []string }

func (e *MovedError) Error() string {
	return "these files were changed in the folder meanwhile, so nothing was written: " + strings.Join(e.Paths, ", ")
}

func (e *MovedError) Unwrap() error { return ErrMoved }

const manifestName = "change.json"

/*
 * Accept writes the changes of the copy into the folder and keeps the
 * change in dir (which must not exist), with what each file held before.
 * Nothing is written when any file was changed in the folder meanwhile;
 * a failure part of the way puts back what was written.
 */
func Accept(b Base, changes []FileChange, dir string, k Kept) (Kept, error) {
	if len(changes) == 0 {
		return k, errors.New("there is nothing to accept")
	}

	folder, err := os.OpenRoot(b.Folder)
	if err != nil {
		return k, err
	}
	defer folder.Close()

	work, err := os.OpenRoot(b.Work)
	if err != nil {
		return k, err
	}
	defer work.Close()

	type planned struct {
		file   KeptFile
		before []byte
		after  []byte
	}

	var plan []planned

	var moved []string

	for _, c := range changes {
		rel, err := b.Clean(c.Path)
		if err != nil || rel == "." {
			return k, fmt.Errorf("%s: %v", c.Path, err)
		}

		f := KeptFile{Path: rel, Status: c.Status, Mode: 0o644}

		was, existed := b.Files[rel]
		if m, ok := b.Modes[rel]; ok {
			f.Mode = m
		}

		before, beforeErr := regularIn(folder, rel)

		switch {
		case existed && (beforeErr != nil || Hash(before) != was):
			moved = append(moved, rel)
		case !existed && !errors.Is(beforeErr, fs.ErrNotExist):
			moved = append(moved, rel)
		}

		if existed {
			f.Before = was
		}

		var after []byte

		if c.Status != Removed {
			after, err = regularIn(work, rel)
			if err != nil {
				return k, fmt.Errorf("%s is not in the working copy any more: %w", rel, err)
			}

			f.After = Hash(after)

			// Only what was shown is written.
			if f.After != c.Hash {
				return k, fmt.Errorf("%w: %s", ErrNotShown, rel)
			}

			// A changed file keeps its own permissions; a new one takes
			// the copy's, without anything beyond read, write and run for
			// its owner and read and run for others.
			if !existed {
				if info, err := work.Lstat(rel); err == nil {
					f.Mode = info.Mode().Perm() & 0o755
				}
			}
		} else if _, err := work.Lstat(rel); err == nil {
			return k, fmt.Errorf("%w: %s", ErrNotShown, rel)
		}

		plan = append(plan, planned{file: f, before: before, after: after})
	}

	if len(moved) > 0 {
		sort.Strings(moved)

		return k, &MovedError{Paths: moved}
	}

	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return k, err
	}

	if err := os.Mkdir(dir, 0o700); err != nil {
		return k, err
	}

	// What was there, kept before anything is written.
	for i := range plan {
		if plan[i].file.Before == "" {
			continue
		}

		name := strconv.Itoa(i)
		if err := os.WriteFile(filepath.Join(dir, name), plan[i].before, 0o600); err != nil {
			os.RemoveAll(dir)

			return k, fmt.Errorf("could not keep %s before writing it: %w", plan[i].file.Path, err)
		}

		plan[i].file.Copy = name
	}

	k.At = time.Now()
	k.Folder = b.Folder

	for _, p := range plan {
		k.Files = append(k.Files, p.file)
	}

	if err := saveKept(dir, k); err != nil {
		os.RemoveAll(dir)

		return k, err
	}

	for i, p := range plan {
		var err error

		if p.file.Status == Removed {
			err = folder.Remove(p.file.Path)
		} else {
			err = writeIn(folder, p.file.Path, p.after, p.file.Mode)
		}

		if err != nil {
			// Back to how it was: the files written so far are put back,
			// and any that could not be is named, its copy kept.
			var stuck []string

			for _, q := range plan[:i] {
				if restore(folder, q.file, q.before) != nil {
					stuck = append(stuck, q.file.Path)
				}
			}

			if len(stuck) > 0 {
				return k, fmt.Errorf("writing %s: %w; these could not be put back as they were: %s (what they held is kept in %s)",
					p.file.Path, err, strings.Join(stuck, ", "), dir)
			}

			os.RemoveAll(dir)

			return k, fmt.Errorf("writing %s: %w (the files written before it were put back)", p.file.Path, err)
		}
	}

	return k, nil
}

func regularIn(root *os.Root, rel string) ([]byte, error) {
	info, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a file", rel)
	}

	return root.ReadFile(rel)
}

// writeIn writes a file beneath the root by a new file beside it and a
// rename, so a reader never sees half of it.
func writeIn(root *os.Root, rel string, body []byte, mode fs.FileMode) error {
	if dir := filepath.Dir(rel); dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	tmp := filepath.Join(filepath.Dir(rel), "."+filepath.Base(rel)+".pn-new-"+strconv.FormatInt(time.Now().UnixNano(), 36))

	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}

	if _, err := f.Write(body); err != nil {
		f.Close()
		root.Remove(tmp)

		return err
	}

	if err := f.Close(); err != nil {
		root.Remove(tmp)

		return err
	}

	if err := root.Chmod(tmp, mode); err != nil {
		root.Remove(tmp)

		return err
	}

	if err := root.Rename(tmp, rel); err != nil {
		root.Remove(tmp)

		return err
	}

	return nil
}

func restore(root *os.Root, f KeptFile, before []byte) error {
	if f.Before == "" {
		err := root.Remove(f.Path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		return err
	}

	return writeIn(root, f.Path, before, f.Mode)
}

func saveKept(dir string, k Kept) error {
	raw, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return err
	}

	tmp := filepath.Join(dir, manifestName+".new")

	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}

	return os.Rename(tmp, filepath.Join(dir, manifestName))
}

// LoadKept reads one kept change.
func LoadKept(dir string) (Kept, error) {
	var k Kept

	raw, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return k, err
	}

	return k, json.Unmarshal(raw, &k)
}

/*
 * Undo puts back what an accepted change wrote, when every file of it is
 * still as the change left it; otherwise nothing is touched and the files
 * changed since are named.
 */
func Undo(dir string) (Kept, error) {
	k, err := LoadKept(dir)
	if err != nil {
		// Not there, or not readable: said without the system's own
		// words, which name the folder the brain keeps changes in
		// (advisory sweep, 2.0.2).
		var where *fs.PathError

		if errors.As(err, &where) {
			return k, errors.New("this change is not kept any more")
		}

		return k, fmt.Errorf("this change is not kept any more: %w", err)
	}

	if k.Undone != nil {
		return k, errors.New("this change was already taken back")
	}

	folder, err := os.OpenRoot(k.Folder)
	if err != nil {
		return k, fmt.Errorf("the folder %s cannot be opened: %w", k.Folder, err)
	}
	defer folder.Close()

	var moved []string

	befores := make([][]byte, len(k.Files))

	for i, f := range k.Files {
		now, err := regularIn(folder, f.Path)

		switch {
		case f.After == "" && !errors.Is(err, fs.ErrNotExist):
			moved = append(moved, f.Path)
		case f.After != "" && (err != nil || Hash(now) != f.After):
			moved = append(moved, f.Path)
		}

		if f.Before != "" {
			body, err := os.ReadFile(filepath.Join(dir, f.Copy))
			if err != nil || Hash(body) != f.Before {
				return k, fmt.Errorf("the kept copy of %s cannot be read", f.Path)
			}

			befores[i] = body
		}
	}

	if len(moved) > 0 {
		sort.Strings(moved)

		return k, &MovedError{Paths: moved}
	}

	// What each holds now, to go back to if putting one back fails.
	nows := make([][]byte, len(k.Files))
	for i, f := range k.Files {
		if f.After != "" {
			nows[i], _ = regularIn(folder, f.Path)
		}
	}

	for i, f := range k.Files {
		if err := restore(folder, f, befores[i]); err != nil {
			var stuck []string

			for j, g := range k.Files[:i] {
				back := KeptFile{Path: g.Path, Before: g.After, Mode: g.Mode}
				if restore(folder, back, nows[j]) != nil {
					stuck = append(stuck, g.Path)
				}
			}

			if len(stuck) > 0 {
				return k, fmt.Errorf("putting %s back: %w; these are now half put back: %s", f.Path, err, strings.Join(stuck, ", "))
			}

			return k, fmt.Errorf("putting %s back: %w (the files before it were left as they were)", f.Path, err)
		}
	}

	now := time.Now()
	k.Undone = &now

	return k, saveKept(dir, k)
}

// KeptIn is every change kept in dir, newest first.
func KeptIn(dir string) []Kept {
	entries, _ := os.ReadDir(dir)

	var out []Kept

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}

		if k, err := LoadKept(filepath.Join(dir, e.Name())); err == nil && k.ID == e.Name() {
			out = append(out, k)
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })

	return out
}

// Keep how many and how long.
const (
	KeptMost = 30
	KeptLong = 30 * 24 * time.Hour
)

// Tidy removes kept changes beyond the newest KeptMost and older than
// KeptLong.
func Tidy(dir string, now time.Time) {
	for i, k := range KeptIn(dir) {
		if i >= KeptMost || now.Sub(k.At) > KeptLong {
			os.RemoveAll(filepath.Join(dir, k.ID))
		}
	}
}
