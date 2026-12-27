package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/server"
	"pn-scripts-assistant/internal/brain/storage"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/vault"
	"pn-scripts-assistant/internal/brain/window"
	"pn-scripts-assistant/internal/setup"
)

/*
 * The folder chosen in setup is the folder the brain is in.
 *
 * Setup writes its answers (the terms, the model, the name) where the brain
 * already is, because a start makes one before setup opens. The choice used
 * to make a second, empty brain in the chosen folder and note that one: the
 * running program went on in the first and noted it again, so the folder was
 * accepted and never used, or the next start opened the empty one and asked
 * everything once more (found 27.12.2026).
 */

// sameFolder is whether two paths are one folder, through a link too.
func sameFolder(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}

	x, err := os.Stat(a)
	if err != nil {
		return false
	}

	y, err := os.Stat(b)

	return err == nil && os.SameFile(x, y)
}

/*
 * keepWhereChosen puts the brain in the folder chosen in setup, and reports
 * whether the brain to open is another one than before. The caller holds the
 * brain and has closed its database; letGo gives up what it holds.
 *
 * A folder that holds a brain already is opened as it is: two are never
 * mixed. That it opens is for the caller to see, and to go back if not. Anything else is a move like the move command's, with every file
 * read back before the original goes. On an error with false, the brain is
 * where it was, whole.
 */
func keepWhereChosen(root paths.Root, chosen string, letGo func() error) (bool, error) {
	if chosen == "" || sameFolder(root.Path, chosen) {
		return false, nil
	}

	if err := paths.NotFor(chosen); err != nil {
		return false, err
	}

	marker := filepath.Join(chosen, paths.Marker)

	if _, err := os.Stat(marker); err == nil {
		if assistantRuns(chosen) {
			return false, setup.ErrRunsThere
		}

		if _, err := paths.Choose(chosen); err != nil {
			return false, err
		}

		return true, letGo()
	}

	// A folder of somebody's own files: nothing of theirs is written over.
	if name, err := inTheWay(root.Path, chosen); err != nil {
		return false, err
	} else if name != "" {
		return false, setup.InTheWay{Name: name}
	}

	had := foldersOf(root.Path, chosen)

	rep, err := paths.Move(root, chosen, false, nil, letGo)
	if err == nil {
		return true, nil
	}

	if rep.Files > 0 && rep.Verified == rep.Files {
		// All of it is there and noted; only what was left behind could not
		// be removed.
		fmt.Fprintf(os.Stderr, "\n  %v\n\n", err)

		return true, nil
	}

	// Cut short: the copies go again. They are somebody's memory, and would
	// stand in the way of the next try.
	if rep.Files > 0 {
		takeBack(root.Path, chosen, had)
	}

	return false, err
}

// foldersOf is the brain's folders that a folder has already, by their
// place in it; "." is the folder itself.
func foldersOf(root, chosen string) map[string]bool {
	had := map[string]bool{}

	_ = eachOf(root, func(rel string, d fs.DirEntry) error {
		if d.IsDir() {
			_, err := os.Lstat(filepath.Join(chosen, rel))
			had[rel] = err == nil
		}

		return nil
	})

	return had
}

// takeBack removes from the chosen folder what a move cut short copied into
// it: none of the brain's files was there before (inTheWay), and the folders
// that were are left.
func takeBack(root, chosen string, had map[string]bool) {
	var folders []string

	_ = eachOf(root, func(rel string, d fs.DirEntry) error {
		if d.IsDir() {
			if !had[rel] {
				folders = append(folders, rel)
			}

			return nil
		}

		_ = os.Remove(filepath.Join(chosen, rel))

		return nil
	})

	// The innermost first; one that holds anything else stays.
	for _, rel := range slices.Backward(folders) {
		_ = os.Remove(filepath.Join(chosen, rel))
	}
}

// eachOf walks the brain, behind a link too, all but its lock.
func eachOf(root string, visit func(rel string, d fs.DirEntry) error) error {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}

	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() == storage.RunningLock {
			return err
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		return visit(rel, d)
	})
}

// inTheWay is the first file of the brain that the folder already has.
func inTheWay(root, chosen string) (string, error) {
	found := ""

	err := eachOf(root, func(rel string, d fs.DirEntry) error {
		if d.IsDir() {
			return nil
		}

		if _, err := os.Lstat(filepath.Join(chosen, rel)); err == nil {
			found = rel

			return fs.SkipAll
		}

		return nil
	})

	return found, err
}

// sayNotKept says that the chosen folder is not used, where it can be seen:
// on Windows the program has no terminal.
func sayNotKept(chosen, root string, why error) {
	title, text := setup.NotKept(chosen, root, why)

	fmt.Fprintf(os.Stderr, "\n  %s\n\n", text)
	window.Alert(title, text)
}

/*
 * openWhereChosen closes the brain that is open, puts it where setup was
 * told to keep it, and opens and holds it there. The folder not usable, the
 * brain is opened where it was, and that is said.
 *
 * What it returns is to be closed and released by the caller, whatever the
 * error is: a nil database and lock close and release as nothing.
 */
func openWhereChosen(db *store.DB, root paths.Root, lock *server.Lock, chosen string) (*store.DB, paths.Root, *server.Lock, error) {
	if chosen == "" || sameFolder(root.Path, chosen) {
		return db, root, lock, nil
	}

	if err := db.Close(); err != nil {
		return nil, root, lock, fmt.Errorf("closing the brain to move it: %w", err)
	}

	letGo := sync.OnceValue(lock.Release)

	if _, err := keepWhereChosen(root, chosen, letGo); err != nil {
		sayNotKept(chosen, root.Path, err)
	}

	// Held again below, wherever it is now.
	_ = letGo()

	first := root

	db, root, err := openDB()
	if err != nil && goBack(first, chosen, err) {
		db, root, err = openDB()
	}

	if err != nil {
		return nil, root, nil, err
	}

	lock, err = server.Claim(root.Path)
	if err != nil {
		db.Close()

		return nil, root, nil, err
	}

	return db, root, lock, nil
}

// goBack notes the first brain again when the one in the chosen folder does
// not open (its key is not on this computer, its database is damaged), and
// says so. A brain that was moved has no first one to go back to.
func goBack(first paths.Root, chosen string, why error) bool {
	if _, err := os.Stat(filepath.Join(first.Path, paths.Marker)); err != nil || !isNoted(chosen) {
		return false
	}

	if _, err := paths.Choose(first.Path); err != nil {
		return false
	}

	sayNotKept(chosen, first.Path, why)

	return true
}

// isNoted is whether the next start opens the brain in this folder.
func isNoted(dir string) bool {
	next, err := paths.Find()

	return err == nil && sameFolder(next.Path, dir)
}

// moveWhereChosen is the same for the setup command, which has no database
// open: the assistant it starts afterwards opens the brain where it is now.
func moveWhereChosen(root paths.Root, chosen string) {
	if chosen == "" || sameFolder(root.Path, chosen) {
		return
	}

	lock, err := server.Claim(root.Path)
	if err != nil {
		sayNotKept(chosen, root.Path, err)

		return
	}

	letGo := sync.OnceValue(lock.Release)
	defer letGo()

	if _, err := keepWhereChosen(root, chosen, letGo); err != nil {
		sayNotKept(chosen, root.Path, err)

		return
	}

	// The assistant that starts next could only say that it does not open.
	// Held while it is tried; the lock of a moved brain went with it.
	_ = letGo()

	there, err := server.Claim(chosen)
	if err != nil {
		return
	}
	defer there.Release()

	db, _, err := openDB()

	switch {
	case errors.Is(err, vault.ErrNeedsRecovery):
		// The assistant asks for the key when it starts; here nothing can.
	case err != nil:
		goBack(root, chosen, err)
	default:
		db.Close()
	}
}
