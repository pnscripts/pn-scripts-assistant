package finder

import (
	"database/sql"
	"fmt"
	"os"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Behind reports whether the brain database at copy holds nothing the one
 * at brain does not (review 10.2): every remembered thing and message by
 * number, time and stored length, every lesson by number and time. A
 * backup taken before the brain went on is behind; a copy written on
 * elsewhere (whatever its count of writes) has grown apart, and is not.
 * Read without the key: sealed text is as long whoever reads it.
 */
func Behind(copy, brain string) (bool, error) {
	theirs, err := rowsOf(copy)
	if err != nil {
		return false, err
	}

	ours, err := rowsOf(brain)
	if err != nil {
		return false, err
	}

	for row := range theirs {
		if !ours[row] {
			return false, nil
		}
	}

	return true, nil
}

func rowsOf(db string) (map[string]bool, error) {
	if _, err := os.Stat(db); err != nil {
		return nil, err
	}

	look, err := store.OpenToLook(db, nil)
	if err != nil {
		return nil, err
	}
	defer look.Close()

	rows := map[string]bool{}

	for table, q := range map[string]string{
		"f": `SELECT id, created_at, length(content) FROM knowledge_facts`,
		"l": `SELECT id, created_at, 0 FROM lessons`,
		"m": `SELECT id, created_at, length(content) FROM messages`,
	} {
		if err := addRows(look.SQL(), table, q, rows); err != nil {
			return nil, err
		}
	}

	return rows, nil
}

func addRows(db *sql.DB, table, q string, into map[string]bool) error {
	rows, err := db.Query(q)
	if err != nil {
		// A table an older brain does not have holds nothing.
		return nil
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id   int64
			at   sql.NullString
			size sql.NullInt64
		)

		if err := rows.Scan(&id, &at, &size); err != nil {
			return err
		}

		into[fmt.Sprintf("%s\t%d\t%s\t%d", table, id, at.String, size.Int64)] = true
	}

	return rows.Err()
}
