package store

import (
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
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
	if err := mainLooksWhole(path); err != nil {
		return err
	}

	return walLooksWhole(path + "-wal")
}

// mainLooksWhole is LooksWhole of the database file alone.
func mainLooksWhole(path string) error {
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
 * walLooksWhole: the write-ahead file beside it, when there is one, is
 * whole frames after its header (review 21.1). The main file is copied
 * before it (the names sort that way); opened while it is half copied,
 * SQLite stops at the first torn frame, the newest changes are gone with
 * no error, and the program's writes race the copier on the same file. An
 * empty one (just made, or emptied by a checkpoint) is whole.
 *
 * A shape only defers (review 22.1): a drive pulled out mid-write leaves a
 * torn tail for good, which SQLite drops by design. Whether the place has
 * stopped changing is for the caller to see across looks (ReopenSettled).
 */
func walLooksWhole(wal string) error {
	f, err := os.Open(wal)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}

	size := info.Size()
	if size == 0 {
		return nil
	}

	var h [32]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return ErrNotWhole
	}

	if magic := binary.BigEndian.Uint32(h[0:4]); magic != 0x377f0682 && magic != 0x377f0683 {
		return ErrNotWhole
	}

	page := int64(binary.BigEndian.Uint32(h[8:12]))
	if page < 512 || page > 65536 || page&(page-1) != 0 {
		return ErrNotWhole
	}

	if (size-32)%(page+24) != 0 {
		return ErrNotWhole
	}

	return nil
}

/*
 * WALTailWritten reports whether the last whole frame of the write-ahead
 * file beside the database names a page (review 23.2): a copier that set
 * the file's whole size first and fills it after leaves zeros there, with
 * the same size and time across looks. No write-ahead file, an empty one,
 * or one too short to read: nothing to wait for here.
 */
func WALTailWritten(path string) bool {
	f, err := os.Open(path + "-wal")
	if err != nil {
		return true
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.Size() < 32 {
		return true
	}

	var h [32]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return true
	}

	page := int64(binary.BigEndian.Uint32(h[8:12]))
	if page < 512 || page > 65536 || page&(page-1) != 0 {
		// Not a write-ahead header: zeros too, while being filled.
		return binary.BigEndian.Uint32(h[0:4]) != 0
	}

	frames := (info.Size() - 32) / (page + 24)
	if frames == 0 {
		return true
	}

	var fh [24]byte
	if _, err := f.ReadAt(fh[:], 32+(frames-1)*(page+24)); err != nil {
		return true
	}

	return binary.BigEndian.Uint32(fh[0:4]) != 0
}

// sizeAndTime is what a file's being written changes, "" when it is not
// there.
func sizeAndTime(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}

	return fmt.Sprintf("%d/%d", info.Size(), info.ModTime().UnixNano())
}

/*
 * Whole is LooksWhole and every page read (SQLite's quick check), in place
 * and without a change, and the file and its write-ahead file the same
 * size and time after as before: one still being written is not whole.
 */
func Whole(path string) error { return whole(path, true) }

/*
 * whole is Whole; with wal false the write-ahead file's shape is not
 * looked at (a place seen unchanged across looks: a torn tail there is a
 * write cut short, not a copy going on).
 */
func whole(path string, wal bool) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}

	before := sizeAndTime(path) + " " + sizeAndTime(path+"-wal")

	looks := mainLooksWhole
	if wal {
		looks = LooksWhole
	}

	if err := looks(path); err != nil {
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

	// Neither file changed meanwhile: one still being written is not whole.
	if after := sizeAndTime(path) + " " + sizeAndTime(path+"-wal"); after != before {
		return ErrNotWhole
	}

	return nil
}
