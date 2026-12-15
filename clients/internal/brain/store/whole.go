package store

import (
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

/*
 * Whole and LooksWhole: is the database at a place all there?
 *
 * Soak 12h-1 (21:54): the brain was copied back onto its drive while the
 * program ran, the program opened the database half written, wrote into
 * it, and every write after failed with a short read (disk I/O error 522).
 * Nothing that is still being copied is opened: its first page says how
 * many pages it has, and a file holding fewer is not all there yet.
 */

// ErrNotWhole is a database that is not all there yet: being copied, or
// cut short.
var ErrNotWhole = errors.New("the database is not all there yet (still being copied, or cut short)")

const sqliteMagic = "SQLite format 3\x00"

/*
 * LooksWhole is the light look, one read of the first 100 bytes: a
 * database file whose size is whole pages and at least as many as its
 * first page says it has. A file that is not a database at all is not
 * whole either.
 */
func LooksWhole(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}

	var h [100]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return ErrNotWhole
	}

	if string(h[:16]) != sqliteMagic {
		return ErrNotWhole
	}

	page := int64(binary.BigEndian.Uint16(h[16:18]))
	if page == 1 {
		page = 65536
	}

	if page < 512 || page&(page-1) != 0 {
		return ErrNotWhole
	}

	size := info.Size()
	if size%page != 0 {
		return ErrNotWhole
	}

	// The page count in the header is believed only when the header says
	// it is (the change counter equals the version it is valid for).
	pages := int64(binary.BigEndian.Uint32(h[28:32]))
	valid := binary.BigEndian.Uint32(h[24:28]) == binary.BigEndian.Uint32(h[92:96])

	if valid && pages > 0 && size < pages*page {
		return ErrNotWhole
	}

	return nil
}

/*
 * Whole is LooksWhole and every page read (SQLite's quick check), in place
 * and without a change, and the file the same size and time after as
 * before: one still being written is not whole.
 */
func Whole(path string) error {
	before, err := os.Stat(path)
	if err != nil {
		return err
	}

	if err := LooksWhole(path); err != nil {
		return err
	}

	look, err := sql.Open("sqlite", lookDSN(path, false))
	if err != nil {
		return err
	}
	defer look.Close()

	var verdict string
	if err := look.QueryRow(`PRAGMA quick_check(1)`).Scan(&verdict); err != nil || verdict != "ok" {
		return ErrNotWhole
	}

	after, err := os.Stat(path)
	if err != nil {
		return err
	}

	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return ErrNotWhole
	}

	return nil
}
