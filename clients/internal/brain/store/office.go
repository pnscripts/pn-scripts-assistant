package store

import (
	"database/sql"
	"errors"
	"time"
	"unicode/utf8"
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

/*
 * What was read from an office's documents belongs to that office.
 *
 * Everything known of a document is kept under its place: what was agreed,
 * corrected, forgotten, said no to, when it was read. The documents of every
 * office are kept in the one folder of the brain, so a document of another
 * office by the same name has the same place. Its rows are therefore put
 * away under the office's ID while the library is another's, and taken out
 * again when it is this office's: no question asked about a place has to
 * know that there are offices (fourth review, 27.12.2026: each that had to
 * remember it, and forgot, believed or refused a line in the wrong one).
 */

// putAway begins the place of a row that belongs to an office whose library
// is not here: the office's ID and a bar follow, then the place itself.
const putAway = "office:"

func putAwayFor(id string) string { return putAway + id + "|" }

// officePlaces are the ways a place under the library's folder is written.
func officePlaces(under string) []string {
	var out []string

	for _, by := range []string{"", CorrectedFrom} {
		for _, kind := range []string{"document:", "reading:", "project:"} {
			out = append(out, by+kind+under)
		}
	}

	return out
}

/*
 * SwitchLibraryOffice says that the library under the folder (a place as
 * learning.Portable writes it, with the slash) is the office id's from now
 * on. What is known from the one before is put away, what is known from this
 * one is taken out, in one transaction. Its documents are gone by then:
 * nothing of them stays believed, and no card of them waits.
 */
func (d *DB) SwitchLibraryOffice(id, under string) error {
	was, err := d.LibraryOffice()
	if err != nil || was == id {
		return err
	}

	tx, err := d.sql().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)

	// Nothing is known of an office before the first.
	if was != "" {
		for _, place := range officePlaces(under) {
			// The length counts characters, as SQLite does.
			n := utf8.RuneCountInString(place)

			if _, err := tx.Exec(`UPDATE knowledge_facts SET retired_at = ?, why_retired = ?, updated_at = ?
				WHERE substr(source, 1, ?) = ? AND retired_at IS NULL AND superseded_by IS NULL`,
				now, OfficeTookBack, now, n, place); err != nil {
				return err
			}

			if _, err := tx.Exec(`UPDATE knowledge_facts SET why_retired = ?, updated_at = ?
				WHERE substr(source, 1, ?) = ? AND why_retired = ?`, OfficeTookBack, now, n, place, NoLongerSaid); err != nil {
				return err
			}

			// Read again when it is this office's once more.
			if _, err := tx.Exec(`DELETE FROM read_marks WHERE substr(source, 1, ?) = ?`, n, place); err != nil {
				return err
			}

			if _, err := tx.Exec(`UPDATE lessons SET status = 'rejected', updated_at = ?
				WHERE substr(source, 1, ?) = ? AND status = 'proposed'`, now, n, place); err != nil {
				return err
			}

			for _, table := range []string{"knowledge_facts", "lessons", "read_again"} {
				if _, err := tx.Exec(`UPDATE `+table+` SET source = ? || source WHERE substr(source, 1, ?) = ?`,
					putAwayFor(was), n, place); err != nil {
					return err
				}
			}
		}
	}

	mine := putAwayFor(id)

	for _, table := range []string{"knowledge_facts", "lessons", "read_again"} {
		if _, err := tx.Exec(`UPDATE `+table+` SET source = substr(source, ?) WHERE substr(source, 1, ?) = ?`,
			utf8.RuneCountInString(mine)+1, utf8.RuneCountInString(mine), mine); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`INSERT INTO brain_identity (name, value) VALUES (?, ?)
		ON CONFLICT(name) DO UPDATE SET value = excluded.value`, libraryOffice, id); err != nil {
		return err
	}

	return tx.Commit()
}

// RetirePutAway stops believing what belongs to an office whose library is
// not here: a yes or a "bring back" that ended after it was put away.
func (d *DB) RetirePutAway() error {
	now := time.Now().UTC().Format(time.RFC3339)

	_, err := d.sql().Exec(`UPDATE knowledge_facts SET retired_at = ?, why_retired = ?, updated_at = ?
		WHERE source LIKE '`+putAway+`%' AND retired_at IS NULL AND superseded_by IS NULL`, now, OfficeTookBack, now)

	return err
}
