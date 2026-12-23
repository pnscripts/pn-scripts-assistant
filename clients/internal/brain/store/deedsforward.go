package store

import (
	"fmt"
	"time"
)

/*
 * The record of what was done, read forward by its number: for the audit
 * log of an office (2.0.0, Business), which follows the record with a
 * cursor and writes each line once.
 */

/*
 * DeedLine is one deed as an office's log may know it: when, which tool
 * and how it ended. Not its summary, what was asked or what came back:
 * those carry the call's own words (a path, a recipient, a text), and
 * this reading is the only one the log is written from, so they are not
 * read here at all.
 */
type DeedLine struct {
	ID      int64
	At      time.Time
	Tool    string
	Outcome string
}

// DeedsAfter are up to limit deeds with an id above id, oldest first.
func (d *DB) DeedsAfter(id int64, limit int) ([]DeedLine, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}

	rows, err := d.sql().Query(
		`SELECT id, tool, outcome, created_at FROM deeds WHERE id > ? ORDER BY id ASC LIMIT ?`, id, limit)
	if err != nil {
		return nil, fmt.Errorf("reading what was done: %w", err)
	}
	defer rows.Close()

	var out []DeedLine

	for rows.Next() {
		var (
			line    DeedLine
			created string
		)

		if err := rows.Scan(&line.ID, &line.Tool, &line.Outcome, &created); err != nil {
			return nil, err
		}

		line.At, _ = time.Parse(time.RFC3339Nano, created)

		out = append(out, line)
	}

	return out, rows.Err()
}

// CountDeedsAfter is how many deeds have an id above id, in one query.
func (d *DB) CountDeedsAfter(id int64) (int, error) {
	var n int

	err := d.sql().QueryRow(`SELECT COUNT(*) FROM deeds WHERE id > ?`, id).Scan(&n)

	return n, err
}

// LatestDeed is the id of the newest deed, 0 when there is none.
func (d *DB) LatestDeed() (int64, error) {
	var id int64

	err := d.sql().QueryRow(`SELECT COALESCE(MAX(id), 0) FROM deeds`).Scan(&id)

	return id, err
}
