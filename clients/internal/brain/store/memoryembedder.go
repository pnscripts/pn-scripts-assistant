package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

/*
 * MemoryEmbedder is the model this brain's memory vectors were made by;
 * empty when nothing has been written down yet (a new brain, or one from
 * before 1.6 at its first start).
 *
 * A question is compared with every remembered thing at once, so all of
 * them must come from one model. The settings name the model to ask; this
 * names the model that answered, and where the two differ the store is
 * right once there are vectors (see memoryModel in package brain).
 */
func (d *DB) MemoryEmbedder() (string, error) {
	var model string

	err := d.sql().QueryRow(`SELECT model FROM memory_embedder WHERE id = 1`).Scan(&model)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("reading which model the memory was embedded by: %w", err)
	}

	return model, nil
}

// SetMemoryEmbedder writes down the model the memory's vectors are made by.
func (d *DB) SetMemoryEmbedder(model string) error {
	model = strings.TrimSpace(model)
	if model == "" {
		return errors.New("the memory's model has no name")
	}

	if _, err := d.sql().Exec(
		`INSERT INTO memory_embedder (id, model) VALUES (1, ?)
		 ON CONFLICT(id) DO UPDATE SET model = excluded.model`, model); err != nil {
		return fmt.Errorf("writing down which model the memory is embedded by: %w", err)
	}

	return nil
}

/*
 * MemoryVectors is how many facts carry a vector (in use, retired or
 * replaced) and how long those vectors are: the length most of them have.
 * A memory of one model has one length; where an older fault left two,
 * the larger group is the memory.
 */
func (d *DB) MemoryVectors() (count, length int, err error) {
	rows, err := d.sql().Query(`
		SELECT COALESCE(dimensions, 0), COUNT(*)
		FROM knowledge_facts
		WHERE embedding IS NOT NULL
		GROUP BY COALESCE(dimensions, 0)`)
	if err != nil {
		return 0, 0, fmt.Errorf("counting the memory's vectors: %w", err)
	}
	defer rows.Close()

	most := 0

	for rows.Next() {
		var dimensions, n int

		if err := rows.Scan(&dimensions, &n); err != nil {
			return 0, 0, err
		}

		count += n

		if n > most {
			most, length = n, dimensions
		}
	}

	return count, length, rows.Err()
}

// ErrMemoryChanged says a change of the memory's model was handed vectors
// for other facts than the memory has: something was learned, restored or
// deleted since the list was made. Nothing was changed; list again.
var ErrMemoryChanged = errors.New("the memory is not what the new vectors were made for")

/*
 * FactsWithVectors is every fact that carries a vector, in use or retired
 * or replaced: the ones a change of the memory's model must give a new
 * vector. A retired fact can be restored, and comes back with the vector
 * it has.
 */
func (d *DB) FactsWithVectors() ([]Fact, error) {
	rows, err := d.sql().Query(`
		SELECT id, COALESCE(category, 'unknown'), content
		FROM knowledge_facts
		WHERE embedding IS NOT NULL
		ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Fact

	for rows.Next() {
		var f Fact

		if err := rows.Scan(&f.ID, &f.Category, &f.Content); err != nil {
			return nil, err
		}

		out = append(out, f)
	}

	return out, rows.Err()
}

/*
 * ReplaceEmbeddings gives every fact named its new vector and writes down
 * the model that made them, together or not at all.
 *
 * One fact at a time, a failure half way leaves a memory made by two models
 * under one name. The vectors are worked out first, by the caller, and
 * handed over whole; a fact that is not there, or a vector with nothing in
 * it, refuses all of them. So does a fact with a vector that was handed
 * none (ErrMemoryChanged): retired, replaced or learned a moment ago, its
 * old vector would be one of another model among these.
 */
func (d *DB) ReplaceEmbeddings(model string, vectors map[int64][]float32) error {
	model = strings.TrimSpace(model)
	if model == "" {
		return errors.New("the memory's model has no name")
	}

	tx, err := d.sql().Begin()
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC().Format(time.RFC3339)

	for id, vector := range vectors {
		if len(vector) == 0 {
			return fmt.Errorf("fact %d was given no vector", id)
		}

		res, err := tx.Exec(
			`UPDATE knowledge_facts SET embedding = ?, dimensions = ?, updated_at = ? WHERE id = ?`,
			d.sealBlob(EncodeVector(vector)), len(vector), now, id)
		if err != nil {
			return fmt.Errorf("replacing the vector of fact %d: %w", id, err)
		}

		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return fmt.Errorf("%w: fact %d is not in it", ErrMemoryChanged, id)
		}
	}

	// Counted inside the same transaction: every fact that has a vector
	// now has one of this model, or none of them was changed.
	var with int

	if err := tx.QueryRow(`SELECT COUNT(*) FROM knowledge_facts WHERE embedding IS NOT NULL`).Scan(&with); err != nil {
		return fmt.Errorf("counting the facts that carry a vector: %w", err)
	}

	if with != len(vectors) {
		return fmt.Errorf("%w: %d carry one, %d were handed over", ErrMemoryChanged, with, len(vectors))
	}

	if _, err := tx.Exec(
		`INSERT INTO memory_embedder (id, model) VALUES (1, ?)
		 ON CONFLICT(id) DO UPDATE SET model = excluded.model`, model); err != nil {
		return fmt.Errorf("writing down which model the memory is embedded by: %w", err)
	}

	return tx.Commit()
}
