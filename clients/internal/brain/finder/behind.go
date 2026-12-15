package finder

import (
	"database/sql"
	"os"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Behind reports whether the brain database at copy holds nothing written
 * anywhere but in the brain at brain (reviews 10.2 and 11.1): a backup
 * taken before the brain went on. A copy holds something written
 * elsewhere, and has grown apart, when one of its remembered things,
 * lessons or messages is
 *   - numbered past every number the brain ever gave out in that table
 *     (sqlite_sequence: numbers are never given out twice);
 *   - numbered as one of the brain's but made at another time, or holding
 *     another text (its stored length) the brain did not rewrite since
 *     (RewritePaths sets updated_at);
 *   - changed later on the copy than in the brain (updated_at).
 *   - one the brain does not have, made after the newest row the copy
 *     and the brain still share in its table (written on the copy under a
 *     number the brain gave out and forgot since).
 * One the brain has let go of since (a lesson tidied, a fact deleted) is
 * not: its number is within the brain's, made before what they share.
 * The newest things forgotten in the brain after a backup was taken (the
 * last exchange) cannot be told from things said on the copy under the
 * same numbers: the copy is asked about once, never hidden.
 * Read without the key.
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

	/*
	 * The newest the copy and the brain still share in each table: the
	 * copy was taken after it. A row the brain does not have, made after
	 * that, was written on the copy, even under a number the brain gave
	 * out and forgot since (review 12.1). The newest shared in any table
	 * counts for every table (reviews 13.1 and 14.1).
	 */
	shared, newest := map[string]string{}, ""

	for table, rows := range theirs.rows {
		for id, row := range rows {
			if mine, ok := ours.rows[table][id]; ok && mine.made == row.made && row.made > shared[table] {
				shared[table] = row.made
			}
		}

		if shared[table] > newest {
			newest = shared[table]
		}
	}

	for table, rows := range theirs.rows {
		// The later of the table's own and the copy's newest shared row
		// (review 14.1): what is written on a copy elsewhere is made after
		// both, what the brain held when the copy was taken before.
		taken := max(shared[table], newest)

		for id, row := range rows {
			mine, ok := ours.rows[table][id]

			switch {
			case !ok && (id > ours.given[table] || row.made > taken):
				return false, nil
			case !ok:
				// Let go of in the brain since.
			case mine.made != row.made:
				return false, nil
			case mine.sealed == row.sealed && mine.size != row.size && mine.changed <= row.changed:
				// Another text, not rewritten in the brain since; a text
				// sealed since is as long as sealing makes it (12.3).
				return false, nil
			case row.changed > mine.changed:
				return false, nil
			}
		}
	}

	return true, nil
}

type row struct {
	made, changed string
	size          int64
	sealed        bool
}

type rowSet struct {
	rows  map[string]map[int64]row
	given map[string]int64
}

var behindTables = map[string]string{
	"conversations":   `SELECT id, created_at, COALESCE(updated_at, ''), 0, 0 FROM conversations`,
	"knowledge_facts": `SELECT id, created_at, COALESCE(updated_at, ''), length(content), substr(content, 1, 10) = 'pnsealed1:' FROM knowledge_facts`,
	"lessons":         `SELECT id, created_at, COALESCE(updated_at, ''), length(content), substr(content, 1, 10) = 'pnsealed1:' FROM lessons`,
	"messages":        `SELECT id, created_at, '', length(content), substr(content, 1, 10) = 'pnsealed1:' FROM messages`,
}

func rowsOf(db string) (rowSet, error) {
	set := rowSet{rows: map[string]map[int64]row{}, given: map[string]int64{}}

	if _, err := os.Stat(db); err != nil {
		return set, err
	}

	look, err := store.OpenToLook(db, nil)
	if err != nil {
		return set, err
	}
	defer look.Close()

	for table, q := range behindTables {
		set.rows[table] = map[int64]row{}

		if err := addRows(look.SQL(), q, set.rows[table]); err != nil {
			return set, err
		}

		var seq sql.NullInt64
		if err := look.SQL().QueryRow(`SELECT seq FROM sqlite_sequence WHERE name = ?`, table).Scan(&seq); err == nil {
			set.given[table] = seq.Int64
		}

		// Never below the largest number there.
		for id := range set.rows[table] {
			if id > set.given[table] {
				set.given[table] = id
			}
		}
	}

	return set, nil
}

func addRows(db *sql.DB, q string, into map[int64]row) error {
	rows, err := db.Query(q)
	if err != nil {
		// A table an older brain does not have holds nothing.
		return nil
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id            int64
			made, changed sql.NullString
			size          sql.NullInt64
			sealed        sql.NullBool
		)

		if err := rows.Scan(&id, &made, &changed, &size, &sealed); err != nil {
			return err
		}

		into[id] = row{made: made.String, changed: changed.String, size: size.Int64, sealed: sealed.Bool}
	}

	return rows.Err()
}
