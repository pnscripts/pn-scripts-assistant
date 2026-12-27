package paths

import (
	"errors"
	"fmt"
	"path/filepath"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/storage"
	"pn-scripts-assistant/internal/brain/store"
)

// ErrNotKept is a folder no brain is opened from by itself: the system
// empties a temporary folder and the trash, so the note of a brain there is
// never believed (see believed), and the next start would make a new one.
var ErrNotKept = errors.New("that folder is temporary or in the trash, and is emptied by the system")

// NotFor is why a brain cannot be put in a folder, or nil.
func NotFor(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}

	if finder.Temporary(abs) || finder.InTrash(abs) {
		return ErrNotKept
	}

	return nil
}

/*
 * Move moves the brain at r to the folder to (storage.Move: every file
 * copied and read back before the original is removed, or kept when
 * keepSource), and notes it there: the note of where the brain is, and
 * what this computer knows of it (the storage it is on now, how far it is
 * written, the storage in its marker).
 *
 * The program moved it, so the next start opens it there without asking
 * (soak 12h-2, 15.12.2026): unnoted, the note named the old place, a
 * drive left empty was taken for one unplugged and the brain was waited
 * for; on another storage it was asked about as a clone; and with the
 * original kept, the original went on being opened.
 *
 * Noted whenever every file is at to and read back, also when only the
 * removal of the original failed.
 */
func Move(r Root, to string, keepSource bool, progress func(path string, done, total int), beforeRemove func() error) (storage.MoveReport, error) {
	/*
	 * A brain named for this run (PN_SCRIPTS_ASSISTANT_DATA_ROOT) or kept
	 * beside a portable program is found by that, never by a note: moved,
	 * it would not be found again, and nothing here could say so (review
	 * 17.3). Refused, saying what to do.
	 */
	if r.Borrowed {
		return storage.MoveReport{From: r.Path, To: to}, fmt.Errorf(
			"the brain at %s is the one named for this run (PN_SCRIPTS_ASSISTANT_DATA_ROOT) or kept beside a portable copy "+
				"of the program; move its folder yourself and name the new place the same way", r.Path)
	}

	if account.GoesWithThePackage(to) {
		return storage.MoveReport{From: r.Path, To: to}, account.ErrGoesWithThePackage
	}

	if err := NotFor(to); err != nil {
		return storage.MoveReport{From: r.Path, To: to}, err
	}

	/*
	 * Noted before the original is let go (review 18.1): a program that
	 * starts then is sent to the new place.
	 */
	note := func() error {
		if dest, err := filepath.Abs(to); err == nil {
			if moved, err := read(dest); err == nil && moved.ID == r.ID {
				Remember(moved)
			}
		}

		if beforeRemove != nil {
			return beforeRemove()
		}

		return nil
	}

	rep, err := storage.MoveHeld(r.Path, to, keepSource, progress, note)
	if rep.Files == 0 || rep.Verified != rep.Files {
		return rep, err
	}

	dest, aerr := filepath.Abs(to)
	if aerr != nil {
		return rep, err
	}

	moved, rerr := read(dest)
	if rerr != nil || moved.ID != r.ID {
		if err == nil {
			err = fmt.Errorf("the brain was copied to %s but cannot be read there: %v", dest, rerr)
		}

		return rep, err
	}

	Remember(moved)

	if moved.ID != "" {
		if id, ierr := store.IdentityOf(moved.DatabasePath()); ierr == nil {
			dev := deviceOf(dest)

			_ = RecordKnown(moved.ID, id, dev, dest)
			markDevice(moved, dev)
		}
	}

	return rep, err
}
