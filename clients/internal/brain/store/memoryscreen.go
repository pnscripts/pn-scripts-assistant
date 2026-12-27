package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

/*
 * What the Memory screen reads and changes (1.6, interface 2.0 step 3):
 * every fact still believed with where it came from, how often it was used
 * and when it was learned; forgetting one so that it can be brought back;
 * and correcting one, which keeps the old wording behind the new.
 */

// MemoryFact is one believed fact as the Memory screen shows it: no vector.
type MemoryFact struct {
	ID        int64     `json:"id"`
	Category  string    `json:"category"`
	Content   string    `json:"content"`
	Source    string    `json:"source"`
	Used      int       `json:"used"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CorrectedFrom marks a fact its person wrote on the Memory screen, in front
// of the source of the fact it corrected: the correction is theirs, and it
// still goes when that place is read again or is gone.
const CorrectedFrom = "you:"

// ForgottenOnTheScreen is why a fact its person forgot is retired: the one
// reason "bring it back" undoes, so nothing retired for another reason (a
// file that is gone, a newer reading) comes back through it.
const ForgottenOnTheScreen = "forgotten by its person"

// CorrectedOnTheScreen is why a fact its person corrected stopped being
// believed: the corrected wording supersedes it.
const CorrectedOnTheScreen = "corrected by its person"

// BelievedFacts is every fact still believed, newest first. With ids, only
// those (believed or not is still asked: a forgotten one is not listed).
func (d *DB) BelievedFacts(ids ...int64) ([]MemoryFact, error) {
	query := `
		SELECT id, COALESCE(category,'unknown'), content, COALESCE(source,''), used_count,
		       created_at, COALESCE(updated_at, created_at)
		FROM knowledge_facts
		WHERE retired_at IS NULL AND superseded_by IS NULL`

	args := []any{}

	if len(ids) > 0 {
		query += ` AND id IN (?` + strings.Repeat(", ?", len(ids)-1) + `)`

		for _, id := range ids {
			args = append(args, id)
		}
	}

	rows, err := d.sql().Query(query+` ORDER BY id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []MemoryFact{}

	for rows.Next() {
		var f MemoryFact
		var created, updated string

		if err := rows.Scan(&f.ID, &f.Category, &f.Content, &f.Source, &f.Used, &created, &updated); err != nil {
			return nil, err
		}

		f.CreatedAt, _ = time.Parse(time.RFC3339, created)
		f.UpdatedAt, _ = time.Parse(time.RFC3339, updated)

		out = append(out, f)
	}

	return out, rows.Err()
}

// ForgetBelieved retires a fact that is still believed, as forgotten by its
// person. False when there was no such fact to forget.
func (d *DB) ForgetBelieved(id int64) (bool, error) {
	now := time.Now().UTC().Format(time.RFC3339)

	res, err := d.sql().Exec(`
		UPDATE knowledge_facts SET retired_at = ?, why_retired = ?, updated_at = ?
		WHERE id = ? AND retired_at IS NULL AND superseded_by IS NULL`,
		now, ForgottenOnTheScreen, now, id)
	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()

	return n == 1, err
}

// BringBackForgotten undoes ForgetBelieved: only a fact its person forgot,
// never one retired for another reason or replaced by another.
func (d *DB) BringBackForgotten(id int64) (bool, error) {
	res, err := d.sql().Exec(`
		UPDATE knowledge_facts SET retired_at = NULL, why_retired = NULL, updated_at = ?
		WHERE id = ? AND why_retired = ? AND superseded_by IS NULL`,
		time.Now().UTC().Format(time.RFC3339), id, ForgottenOnTheScreen)
	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()

	return n == 1, err
}

/*
 * CorrectFact stores the corrected wording as a new fact from its person
 * and retires the old one behind it, in one transaction: two believed
 * versions of one fact, or none, are never seen. The old wording stays,
 * superseded, so "what did it think before" is still answerable. False
 * when the old one is no longer believed (forgotten or replaced meanwhile).
 */
func (d *DB) CorrectFact(id int64, content, source string, embedding []float32) (int64, bool, error) {
	tx, err := d.sql().Begin()
	if err != nil {
		return 0, false, err
	}

	defer tx.Rollback()

	var (
		category string
		reading  sql.NullInt64
	)

	// The correction is of the reading the old wording came from: a later
	// line of that same reading leaves it standing (readings.go).
	err = tx.QueryRow(`
		SELECT COALESCE(category,'conversation'), reading FROM knowledge_facts
		WHERE id = ? AND retired_at IS NULL AND superseded_by IS NULL`, id).Scan(&category, &reading)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}

		return 0, false, err
	}

	now := time.Now().UTC().Format(time.RFC3339)

	var blob, dims any
	if len(embedding) > 0 {
		blob = d.sealBlob(EncodeVector(embedding))
		dims = len(embedding)
	}

	res, err := tx.Exec(`
		INSERT INTO knowledge_facts (category, content, embedding, dimensions, source, created_at, updated_at, reading)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		category, d.seal(content), blob, dims, source, now, now, reading)
	if err != nil {
		return 0, false, fmt.Errorf("storing the correction: %w", err)
	}

	newID, err := res.LastInsertId()
	if err != nil {
		return 0, false, err
	}

	if _, err := tx.Exec(`
		UPDATE knowledge_facts SET superseded_by = ?, retired_at = ?, why_retired = ?, updated_at = ?
		WHERE id = ?`, newID, now, CorrectedOnTheScreen, now, id); err != nil {
		return 0, false, err
	}

	return newID, true, tx.Commit()
}

// CorrectedWordings is every wording its person corrected for one place,
// whether or not the correction is still believed: what a reading of that
// place must not bring back. Not one whose correction went with another
// office: there it was said of another document.
func (d *DB) CorrectedWordings(source string) ([]string, error) {
	now, err := d.WhyOfficeTookBack()
	if err != nil {
		return nil, err
	}

	rows, err := d.sql().Query(`
		SELECT o.content, c.id FROM knowledge_facts o
		JOIN knowledge_facts c ON o.superseded_by = c.id
		WHERE o.why_retired = ? AND c.source = ?`,
		CorrectedOnTheScreen, CorrectedFrom+source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type corrected struct {
		content string
		by      int64
	}

	var all []corrected

	for rows.Next() {
		var c corrected

		if err := rows.Scan(&c.content, &c.by); err != nil {
			return nil, err
		}

		all = append(all, c)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows.Close()

	out := []string{}

	for _, c := range all {
		why, err := d.whyLastRetired(c.by)
		if err != nil {
			return nil, err
		}

		if !strings.HasPrefix(why, OfficeTookBack) || why == now {
			out = append(out, c.content)
		}
	}

	return out, nil
}

// whyLastRetired is why the last of a chain of corrections that begins at
// id is not believed any more; empty when it is.
func (d *DB) whyLastRetired(id int64) (string, error) {
	// Bounded as correctedRoot is.
	for range 64 {
		var (
			next sql.NullInt64
			why  string
		)

		if err := d.sql().QueryRow(`SELECT superseded_by, COALESCE(why_retired,'') FROM knowledge_facts WHERE id = ?`, id).
			Scan(&next, &why); err != nil {
			return "", err
		}

		if !next.Valid {
			return why, nil
		}

		id = next.Int64
	}

	return "", nil
}
