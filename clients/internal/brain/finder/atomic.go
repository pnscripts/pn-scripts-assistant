package finder

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"pn-scripts-assistant/internal/account"
)

/*
 * WriteFileAtomic writes a file so that whoever reads it, whenever, finds
 * either all of the old one or all of the new one: a temporary file beside
 * it, written and flushed to the disk, renamed over it, and the folder
 * flushed so the rename itself survives a power cut.
 *
 * For the small files that decide which brain opens (the note of where it
 * is, the index of what was found): a note cut in half by a power cut is
 * a note that names nothing.
 */
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	account.Guard(path)

	dir := filepath.Dir(path)

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}

	name := tmp.Name()

	fail := func(err error) error {
		tmp.Close()
		os.Remove(name)

		return err
	}

	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}

	if err := tmp.Chmod(perm); err != nil && runtime.GOOS != "windows" {
		return fail(err)
	}

	if err := tmp.Sync(); err != nil {
		return fail(fmt.Errorf("flushing %s: %w", path, err))
	}

	if err := tmp.Close(); err != nil {
		os.Remove(name)

		return err
	}

	if err := os.Rename(name, path); err != nil {
		os.Remove(name)

		return err
	}

	return SyncDir(dir)
}

// SyncDir flushes a folder's own record of its names. Windows has no such
// call and keeps a rename by itself.
func SyncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}

	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()

	return d.Sync()
}
