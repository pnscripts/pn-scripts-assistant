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

// DeedLine is one deed as the audit log keeps it: when, which tool, how
// it ended, and the short redacted sentence "What I did" shows.
type DeedLine struct {
	ID      int64
	At      time.Time
	Tool    string
	Outcome string
	Summary string
}

// DeedsAfter are up to limit deeds with an id above id, oldest first.
func (d *DB) DeedsAfter(id int64, limit int) ([]DeedLine, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}

	rows, err := d.sql().Query(
		`SELECT id, tool, summary, outcome, created_at FROM deeds WHERE id > ? ORDER BY id ASC LIMIT ?`, id, limit)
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

		if err := rows.Scan(&line.ID, &line.Tool, &line.Summary, &line.Outcome, &created); err != nil {
			return nil, err
		}

		line.At, _ = time.Parse(time.RFC3339Nano, created)

		out = append(out, line)
	}

	return out, rows.Err()
}

// LatestDeed is the id of the newest deed, 0 when there is none.
func (d *DB) LatestDeed() (int64, error) {
	var id int64

	err := d.sql().QueryRow(`SELECT COALESCE(MAX(id), 0) FROM deeds`).Scan(&id)

	return id, err
}
