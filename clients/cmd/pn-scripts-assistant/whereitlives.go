package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"pn-scripts-assistant/internal/brain/copies"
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
 * mixed. That it opens is for the caller to see, and to go back if not.
 * Anything else is a move like the move command's, with every file read back
 * before the original goes. On an error with false, the brain is where it
 * was, whole.
 */
func keepWhereChosen(root paths.Root, chosen string, letGo func() error) (bool, error) {
	if chosen == "" || sameFolder(root.Path, chosen) {
		return false, nil
	}

	if err := canKeepIn(root, chosen); err != nil {
		return false, err
	}

	if _, err := os.Stat(filepath.Join(chosen, paths.Marker)); err == nil {
		if _, err := paths.Choose(chosen); err != nil {
			return false, err
		}

		return true, letGo()
	}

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

	return false, err
}

// canKeepIn is whether keepWhereChosen would put the brain in a folder, asked
// as it is chosen, before anything is written.
func canKeepIn(root paths.Root, chosen string) error {
	if sameFolder(root.Path, chosen) {
		return nil
	}

	if err := paths.NotFor(chosen); err != nil {
		return err
	}

	// Never opened as a brain, whatever else it holds.
	if _, err := os.Stat(filepath.Join(chosen, copies.Marker)); err == nil {
		return storage.ErrInTheWay
	}

	if _, err := os.Stat(filepath.Join(chosen, paths.Marker)); err == nil {
		if assistantRuns(chosen) {
			return setup.ErrRunsThere
		}

		return nil
	}

	return storage.CanMove(root.Path, chosen)
}

// alert waits on Windows until it is read; a test reads it.
var alert = window.Alert

// sayNotKept says that the chosen folder is not used, where it can be seen:
// on Windows the program has no terminal.
func sayNotKept(chosen, root string, why error) {
	title, text := setup.NotKept(chosen, root, why)

	fmt.Fprintf(os.Stderr, "\n  %s\n\n", text)
	alert(title, text)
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
	if errors.Is(err, server.ErrAlreadyRunning) {
		err = setup.ErrOpenNow
	}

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
