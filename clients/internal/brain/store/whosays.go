package store

import (
	"database/sql"
	"time"
)

// SaysUnknown is the documents of which an earlier version did not put on
// record all that they say (migration 55).
func (d *DB) SaysUnknown() ([]string, error) {
	return d.wordings(`SELECT source FROM says_unknown ORDER BY rowid`)
}

// SaysKnown takes documents off that list.
func (d *DB) SaysKnown(sources ...string) error {
	return inBites(d, sources, func(tx *sql.Tx, source string) error {
		_, err := tx.Exec(`DELETE FROM says_unknown WHERE source = ?`, source)

		return err
	})
}

// LinesOfDocuments is every line on record of every document, whatever
// became of it, in the order they came.
func (d *DB) LinesOfDocuments() ([]TurnedAway, error) {
	rows, err := d.sql().Query(`SELECT id, source, content, COALESCE(reading, id) FROM lessons
		WHERE source LIKE 'reading:%' AND COALESCE(confidence, '') <> ? ORDER BY id`, Unsaid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TurnedAway

	for rows.Next() {
		var l TurnedAway
		if err := rows.Scan(&l.ID, &l.Source, &l.Content, &l.Reading); err != nil {
			return nil, err
		}

		out = append(out, l)
	}

	return out, rows.Err()
}

// SaysToo puts lines on record as said by their documents and no more, each
// with the reading it is of.
func (d *DB) SaysToo(lines []TurnedAway) error {
	now := time.Now().UTC().Format(time.RFC3339)

	return inBites(d, lines, func(tx *sql.Tx, l TurnedAway) error {
		_, err := tx.Exec(`INSERT INTO lessons (content, status, confidence, source, created_at, updated_at, reading)
			VALUES (?, 'rejected', 'high', ?, ?, ?, ?)`, d.seal(l.Content), l.Source, now, now, l.Reading)

		return err
	})
}
