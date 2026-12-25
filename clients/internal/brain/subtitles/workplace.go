package subtitles

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

/*
 * Where the recogniser writes while it listens, and how what it made gets its
 * place.
 */

const (
	// hiddenFolder is how the folder beside a film begins.
	hiddenFolder = ".pn-subtitles-"

	// inUse is the file in it that says a run is using it: held locked for as
	// long as the run lives, with the name of its computer.
	inUse = "working"

	madeName = "film.srt"
)

// workplace is the folder of one run.
type workplace struct {
	dir  string
	lock *os.File

	// into is the subtitle itself, open, when nothing can be made beside the
	// film and only its words can be replaced.
	into *os.File

	keep bool
}

/*
 * newWorkplace makes a folder beside the film. When the film's folder takes
 * nothing new but the subtitle is there and may be written, as before 2.0.4,
 * the folder is a temporary one. The subtitle is opened now and not when the
 * work is done, so nothing put under its name meanwhile is written through.
 */
func newWorkplace(film, written string) (*workplace, error) {
	beside := filepath.Dir(film)

	clearAbandoned(beside)

	dir, err := os.MkdirTemp(beside, hiddenFolder)
	if err == nil {
		w := &workplace{dir: dir}
		w.hold()

		return w, nil
	}

	into := itsOwnFile(written)
	if into == nil {
		return nil, err
	}

	if dir, err = os.MkdirTemp("", "pn-scripts-assistant-subtitles-"); err != nil {
		into.Close()

		return nil, err
	}

	return &workplace{dir: dir, into: into}, nil
}

// itsOwnFile opens a subtitle that is there, or nothing when it is not a file
// of its own, has a second name (a hard link) or may not be written.
func itsOwnFile(path string) *os.File {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil
	}

	// Of a file with two names the other would change with it.
	open, err := f.Stat()
	if err == nil && hasOneName(f) {
		// By its name, no link followed: what was opened has to be that.
		if named, err := os.Lstat(path); err == nil && named.Mode().IsRegular() && os.SameFile(open, named) {
			return f
		}
	}

	f.Close()

	return nil
}

// hold marks the folder as in use. Where nothing can be locked it stays
// unmarked, and nobody clears it away.
func (w *workplace) hold() {
	f, err := os.OpenFile(filepath.Join(w.dir, inUse), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return
	}

	computer, _ := os.Hostname()

	// Its name last: without it the folder is nobody's to clear.
	if err = lockNow(f); err == nil {
		_, err = f.WriteString(computer)
	}

	if err != nil {
		f.Close()
		os.Remove(f.Name())

		return
	}

	w.lock = f
}

// done takes the folder away, or leaves finished subtitles in it for good.
func (w *workplace) done() {
	if w.into != nil {
		w.into.Close()
	}

	if w.keep {
		os.Remove(filepath.Join(w.dir, inUse))
	}

	if w.lock != nil {
		w.lock.Close()
	}

	if w.keep {
		// Where a file that is open cannot be removed.
		os.Remove(filepath.Join(w.dir, inUse))

		return
	}

	os.RemoveAll(w.dir)
}

/*
 * clearAbandoned removes the folders of runs that ended with the program: a
 * power cut, or somebody ended it. Only one whose mark this computer made and
 * no run holds any more, with nothing in it but what a run puts there. Those
 * that hold finished subtitles somebody was told of have no mark.
 */
func clearAbandoned(beside string) {
	computer, err := os.Hostname()
	if err != nil || computer == "" {
		return
	}

	entries, err := os.ReadDir(beside)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), hiddenFolder) {
			clearOne(filepath.Join(beside, entry.Name()), computer)
		}
	}
}

func clearOne(dir, computer string) {
	held, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for _, entry := range held {
		if name := entry.Name(); !entry.Type().IsRegular() || name != inUse && name != madeName {
			return
		}
	}

	mark := itsOwnFile(filepath.Join(dir, inUse))
	if mark == nil {
		return
	}

	defer mark.Close()

	if lockNow(mark) != nil {
		return
	}

	if by, err := io.ReadAll(io.LimitReader(mark, 1024)); err != nil || string(by) != computer {
		return
	}

	// By their names, never whatever else is there by now. The mark last, and
	// closed first where an open file cannot be removed.
	os.Remove(filepath.Join(dir, madeName))
	mark.Close()
	os.Remove(filepath.Join(dir, inUse))
	os.Remove(dir)
}

// put gives the made subtitles their name, or their words to the file that has
// it.
func (w *workplace) put(made, written string) error {
	if w.into == nil {
		return os.Rename(made, written)
	}

	words, err := os.ReadFile(made)
	if err != nil {
		return err
	}

	before, err := io.ReadAll(w.into)
	if err != nil {
		return err
	}

	if err = rewrite(w.into, words); err != nil {
		// A full disk: what was there comes back.
		if back := rewrite(w.into, before); back != nil {
			return errors.Join(err, back)
		}
	}

	return err
}

func rewrite(f *os.File, words []byte) error {
	if _, err := f.WriteAt(words, 0); err != nil {
		return err
	}

	if err := f.Truncate(int64(len(words))); err != nil {
		return err
	}

	return f.Sync()
}

/*
 * putAside keeps finished subtitles under the first free name beside the one
 * they should have, "Film (2).srt", or where they are when that fails too. The
 * name is taken in the same step that finds it free, so a file another program
 * puts there at that moment is not replaced.
 */
func putAside(made, wanted string) string {
	ending := filepath.Ext(wanted)

	words, err := os.ReadFile(made)
	if err != nil {
		return made
	}

	for n := 2; n < 100; n++ {
		at := fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(wanted, ending), n, ending)

		f, err := os.OpenFile(at, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}

		if err != nil {
			break
		}

		_, err = io.Copy(f, bytes.NewReader(words))
		if closed := f.Close(); err == nil {
			err = closed
		}

		if err != nil {
			os.Remove(at)

			break
		}

		return at
	}

	return made
}
