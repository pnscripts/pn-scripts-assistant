package inroot

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/protect"
)

/*
 * brainMarks are the files that make a folder a brain, or a copy of one.
 * A folder holding any of them is never a ghost, whatever else it holds.
 */
var brainMarks = []string{".brain-root.json", ".brain-copy.json", "brain.sqlite", "brain.sqlite-wal", "brain.sqlite-shm"}

/*
 * sessionNotes are what a running program leaves in its brain's folder
 * about itself (machinecare.SessionName, server.LockName): about a run
 * that is over, so let go rather than folded in.
 */
var sessionNotes = map[string]bool{".session.json": true, ".brain-running": true}

// AsideFolder is where FoldIn keeps, inside the brain, what a ghost held
// differently from it.
const AsideFolder = ".left-behind"

// Folded is what FoldIn did, by paths inside the brain.
type Folded struct {
	// Moved went into the brain, which did not have them.
	Moved []string

	// Same were in the brain already as they were, and let go.
	Same []string

	// Kept were in the brain differently: kept in Aside, the brain's own
	// left as it is.
	Kept  []string
	Aside string

	// Dropped are the notes of a run that is over.
	Dropped []string

	// Removed is whether the ghost is gone.
	Removed bool

	// Foreign is the first thing at the old place the program never
	// makes: the folder is not a ghost and was left as it is.
	Foreign string

	// Linked is the first link in the brain that leads to the old place: that
	// place is a part of the brain and was left as it is.
	Linked string
}

// Folded reports whether there was a ghost to fold in.
func (f Folded) Folded() bool {
	return f.Removed || len(f.Moved)+len(f.Same)+len(f.Kept)+len(f.Dropped) > 0
}

/*
 * FoldIn folds into the brain at into a ghost of it at the place it left:
 * a folder made again there by something that saved while the brain was
 * away (see MkdirAll). Only a folder without any mark of a brain, holding
 * nothing but what the program makes in a brain (made: the names its
 * writers use, given by the caller), is one;
 * a brain or a copy at the old place is left exactly as it is, as is the
 * brain itself and anything inside it or around it.
 *
 * Nothing is lost: what only the ghost holds is moved into the brain;
 * what the brain holds too, byte for byte, is let go; what it holds
 * differently is kept under AsideFolder in the brain, and the brain's own
 * is never written over. The ghost's folders go once empty. A file that
 * cannot be moved stays where it is, and so does the ghost, to be folded
 * at the next opening.
 */
func FoldIn(ghost, into string, made []string, since time.Time) (Folded, error) {
	account.Guard(ghost)
	account.Guard(into)

	var done Folded

	if ghost == "" || into == "" {
		return done, nil
	}

	ghost, into = real(ghost), real(into)

	if ghost == into || sameFile(ghost, into) || inside(ghost, into) || inside(into, ghost) {
		return done, nil
	}

	info, err := os.Lstat(ghost)
	if err != nil || !info.IsDir() {
		return done, nil
	}

	for _, mark := range brainMarks {
		if _, err := os.Lstat(filepath.Join(ghost, mark)); err == nil {
			return done, nil
		}
	}

	if info, err := os.Stat(into); err != nil || !info.IsDir() {
		return done, fmt.Errorf("%w: %s", ErrLeft, into)
	}

	/*
	 * Only what the program's writers make (review 8.1): a brain may have
	 * been kept among a person's own files, and that folder, its brain
	 * gone, is theirs. One thing there the program never makes, and it is
	 * left exactly as it is.
	 */
	entries, err := os.ReadDir(ghost)
	if err != nil {
		return done, err
	}

	for _, e := range entries {
		if !programMade(e.Name(), made) {
			done.Foreign = e.Name()

			return done, nil
		}
	}

	/*
	 * And only what was written there after the brain moved away (since;
	 * coordinator 15.12.2026 on review 10.1): a ghost is by definition
	 * written later. A file from before (the person's, the old brain's
	 * leftovers), or anything but a plain file or folder (a link, a pipe),
	 * and nothing is moved. No moment known, no folder is a ghost.
	 */
	if since.IsZero() {
		done.Foreign = "."

		return done, nil
	}

	if foreign := notWrittenSince(ghost, since); foreign != "" {
		done.Foreign = foreign

		return done, nil
	}

	// A link in the brain that leads to the old place makes the two one: what
	// is there is the brain's own and its only copy (review 3 of 2.0.5).
	back, err := leadsBack(into, ghost)
	if err != nil {
		return done, err
	}

	if back != "" {
		done.Linked = back

		return done, nil
	}

	var files []string

	err = filepath.WalkDir(ghost, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.Type().IsRegular() {
			files = append(files, path)
		}

		return nil
	})
	if err != nil {
		return done, err
	}

	var trouble []error

	stamp := time.Now().UTC().Format("20060102-150405")

	for _, from := range files {
		rel, _ := filepath.Rel(ghost, from)
		to := filepath.Join(into, rel)

		// One file under two names is nothing to put anywhere, or to let go.
		if sameFile(from, to) {
			continue
		}

		switch {
		case sessionNotes[rel]:
			if err := os.Remove(from); err != nil {
				trouble = append(trouble, err)

				continue
			}

			done.Dropped = append(done.Dropped, rel)

		case !exists(to):
			if err := move(from, to); err != nil {
				trouble = append(trouble, err)

				continue
			}

			done.Moved = append(done.Moved, rel)

		case sameBytes(from, to):
			if err := os.Remove(from); err != nil {
				trouble = append(trouble, err)

				continue
			}

			done.Same = append(done.Same, rel)

		default:
			aside := filepath.Join(into, AsideFolder, stamp)

			if err := move(from, filepath.Join(aside, rel)); err != nil {
				trouble = append(trouble, err)

				continue
			}

			done.Aside = aside
			done.Kept = append(done.Kept, rel)
		}
	}

	done.Removed = removeEmpty(ghost)

	return done, errors.Join(trouble...)
}

/*
 * programMade reports whether a name at the top of a brain's folder is
 * one the program makes there: a name in made, the notes of a run, or
 * the hidden file a writer leaves while it writes (".brain.conf.4711").
 */
func programMade(name string, made []string) bool {
	if sessionNotes[name] {
		return true
	}

	for _, m := range made {
		if name == m || strings.HasPrefix(name, "."+m+".") {
			return true
		}
	}

	return false
}

// removeEmpty removes the folders under dir that hold nothing, deepest
// first, and dir itself if it ends empty.
func removeEmpty(dir string) bool {
	var dirs []string

	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, path)
		}

		return nil
	})

	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })

	for _, d := range dirs {
		os.Remove(d) // only an empty one goes
	}

	_, err := os.Lstat(dir)

	return errors.Is(err, fs.ErrNotExist)
}

func exists(path string) bool {
	_, err := os.Lstat(path)

	return err == nil
}

// sameFile is whether two names are one file or folder on the disk, through
// whatever links.
func sameFile(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)

	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// leadsBack is the first link in the brain at into, at any depth, that leads
// to the ghost or into it. A junction of Windows is one. A folder that cannot be
// read may hold one: that is an error.
func leadsBack(into, ghost string) (string, error) {
	found := ""

	err := filepath.WalkDir(into, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
			return nil
		}

		if at := protect.Leads(path); sameFile(at, ghost) || inside(at, ghost) {
			found, _ = filepath.Rel(into, path)

			return fs.SkipAll
		}

		return nil
	})

	return found, err
}

func sameBytes(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)

	if errA != nil || errB != nil || ia.Size() != ib.Size() || !ib.Mode().IsRegular() {
		return false
	}

	ra, errA := os.ReadFile(a)
	rb, errB := os.ReadFile(b)

	return errA == nil && errB == nil && bytes.Equal(ra, rb)
}

/*
 * move puts the file at to, which does not exist, and takes it from where
 * it was: renamed on the same drive, copied whole and flushed first when
 * the ghost is on another one.
 */
func move(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}

	if exists(to) {
		return fmt.Errorf("%s is there already", to)
	}

	if err := os.Rename(from, to); err == nil {
		return nil
	}

	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()

	info, err := src.Stat()
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(to), "."+filepath.Base(to)+".*")
	if err != nil {
		return err
	}

	name := tmp.Name()

	if _, err := io.Copy(tmp, src); err != nil {
		tmp.Close()
		os.Remove(name)

		return err
	}

	tmp.Chmod(info.Mode().Perm())

	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(name)

		return err
	}

	tmp.Close()

	// Not over a file that came meanwhile: looked at again just before.
	if exists(to) {
		os.Remove(name)

		return fmt.Errorf("%s is there already", to)
	}

	if err := os.Rename(name, to); err != nil {
		os.Remove(name)

		return err
	}

	if d, err := os.Open(filepath.Dir(to)); err == nil {
		d.Sync()
		d.Close()
	}

	return os.Remove(from)
}

// real is path absolute, with its links followed where it exists.
func real(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}

	// protect's walk follows a junction of Windows too.
	if at := protect.Leads(abs); at != "" {
		return at
	}

	return abs
}

// inside reports whether path is under dir.
func inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)

	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// notWrittenSince is the first thing in ghost that is not a plain file or
// folder, or was written before since; "" when there is none.
func notWrittenSince(ghost string, since time.Time) string {
	foreign := ""

	err := filepath.WalkDir(ghost, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(ghost, path)

		if !d.IsDir() && !d.Type().IsRegular() {
			foreign = rel

			return fs.SkipAll
		}

		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}

			if info.ModTime().Before(since) {
				foreign = rel

				return fs.SkipAll
			}
		}

		return nil
	})
	if err != nil && foreign == "" {
		return "."
	}

	return foreign
}
