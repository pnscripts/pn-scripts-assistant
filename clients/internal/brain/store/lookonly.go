package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * OpenToLook opens somebody's brain to read it and nothing else: no lock
 * is taken, no migration runs, no journal or shared-memory file is made
 * beside it, and a write is refused by SQLite itself.
 *
 * For the finder, which looks into every brain on the computer, including
 * the one the program has open and brains of an older release that must
 * not be changed by being looked at.
 *
 * A brain whose last writes are still in its write-ahead file (it was not
 * closed: a power cut, a drive pulled out) is read from a private copy of
 * the database and that file, made in a folder of its own and removed on
 * Close; read in place, those writes would not be seen, and read in place
 * with the write-ahead file SQLite would have to write beside it. Every
 * other brain is read where it is, as a file that does not change.
 */
func OpenToLook(path string, key *vault.Key) (*DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}

	source, scratch, err := lookable(path)
	if err != nil {
		return nil, err
	}

	dsn := lookDSN(source, scratch != "")

	handle := sql.OpenDB(connector{dsn: dsn, key: key})
	handle.SetMaxOpenConns(1)

	if err := handle.Ping(); err != nil {
		handle.Close()
		removeScratch(scratch)

		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	db := &DB{path: source, key: key, scratch: scratch, looking: true}
	db.pool.Store(handle)

	return db, nil
}

// lookable is the file to read: the brain's own, or a private copy of it
// and its write-ahead file when that holds writes.
func lookable(path string) (source, scratch string, err error) {
	wal, err := os.Stat(path + "-wal")
	if err != nil || wal.Size() == 0 {
		return path, "", nil
	}

	scratch, err = os.MkdirTemp("", "pn-look-")
	if err != nil {
		return "", "", err
	}

	copyOf := filepath.Join(scratch, "brain.sqlite")

	for _, suffix := range []string{"", "-wal"} {
		if err := copyPlain(path+suffix, copyOf+suffix); err != nil {
			removeScratch(scratch)

			return "", "", err
		}
	}

	return copyOf, scratch, nil
}

func copyPlain(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()

		return err
	}

	return out.Close()
}

/*
 * lookDSN reads in place as immutable (SQLite neither locks nor looks for
 * a journal), and a private copy as an ordinary file asked to make no
 * change (query_only): SQLite folds its write-ahead file in, and the only
 * files it makes for that are beside the copy, in its own folder.
 */
func lookDSN(path string, private bool) string {
	p := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}

	u := url.URL{Scheme: "file", Path: p}

	if private {
		return u.String() + "?_pragma=query_only(1)"
	}

	return u.String() + "?mode=ro&immutable=1&_pragma=query_only(1)"
}

func removeScratch(dir string) {
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

// ErrOnlyLooking is what a brain opened to look refuses to do.
var ErrOnlyLooking = errors.New("this brain was opened to look only")
