package store

import (
	"database/sql"
	"errors"
)

/*
 * The office's marker (2.0.0, Business): a few bytes the Business part
 * keeps here, saying that this brain is a seat of an office, of which
 * one, and the rules it last believed. It is the second place that is
 * said: the first is the office's own file in the brain's folder, which
 * its person can delete with no key. Deleting that file must not shed
 * the office's rules, so the keeper asks here before it says "no office"
 * (package business/seat, marker.go).
 *
 * One row, sealed with the rest of the brain: the seat's own key is in it.
 */

// OfficeMarker is the marker, or nil when this brain is no seat.
func (d *DB) OfficeMarker() ([]byte, error) {
	var marker string

	err := d.sql().QueryRow(`SELECT marker FROM office_seat WHERE id = 1`).Scan(&marker)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	return []byte(marker), nil
}

// SetOfficeMarker keeps the marker; an empty one removes it.
func (d *DB) SetOfficeMarker(marker []byte) error {
	if len(marker) == 0 {
		_, err := d.sql().Exec(`DELETE FROM office_seat WHERE id = 1`)

		return err
	}

	_, err := d.sql().Exec(`INSERT INTO office_seat (id, marker) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET marker = excluded.marker`, d.seal(string(marker)))

	return err
}

// libraryOffice names the row of brain_identity that says whose documents
// the brain's copy of a shared library holds.
const libraryOffice = "library_office"

// LibraryOffice is the ID of the office the documents in the brain's copy
// of a shared library are (or last were) of; empty before the first.
func (d *DB) LibraryOffice() (string, error) {
	var id string

	err := d.sql().QueryRow(`SELECT value FROM brain_identity WHERE name = ?`, libraryOffice).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	return id, err
}

// SetLibraryOffice writes that down. What went with the documents of the
// office before must have been retired by then (WhyOfficeTookBack).
func (d *DB) SetLibraryOffice(id string) error {
	_, err := d.sql().Exec(`INSERT INTO brain_identity (name, value) VALUES (?, ?)
		ON CONFLICT(name) DO UPDATE SET value = excluded.value`, libraryOffice, id)

	return err
}

// WhyOfficeTookBack is why a fact is retired whose document went with the
// office the library is of: what was agreed in one office comes back in
// that one only.
func (d *DB) WhyOfficeTookBack() (string, error) {
	id, err := d.LibraryOffice()
	if err != nil || id == "" {
		return OfficeTookBack, err
	}

	return OfficeTookBack + ": " + id, nil
}
