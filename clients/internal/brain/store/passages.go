package store

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

/*
 * The passage index: every learned document cut into passages, each with its
 * place in the document and, once it has been embedded while nobody was
 * waiting, its vector.
 *
 * Paths and words are sealed like every other personal column, so a document
 * is found by its path here in Go, not in SQL: the documents of a person's
 * folders are thousands, not millions, and the list is read once per bite
 * and once per document read.
 */

// IndexedDocument is one document in the passage index.
type IndexedDocument struct {
	ID       int64
	Path     string
	Size     int64
	Modified time.Time

	// Passages is how many passages it was cut into, and Embedded how many
	// of them carry a vector of the model asked about.
	Passages int
	Embedded int

	// Pages is the highest page a passage is on (0 for a document without
	// pages), and Reason why it holds nothing (the Reason words), or
	// ReasonRecognised.
	Pages  int
	Reason string
}

// Why a document in the index holds nothing, or how its text was had.
const (
	// ReasonNoText: it opened and held no text, most often a scan.
	ReasonNoText = "no-text"

	// ReasonLocked: it is protected with a password.
	ReasonLocked = "locked"

	// ReasonUnreadable: it would not open, or ran out of time every time.
	ReasonUnreadable = "unreadable"

	// ReasonRecognised: a scan whose text was recognised on request.
	ReasonRecognised = "recognised"

	// ReasonLong and ReasonDamaged: only a part of it was read, because it
	// holds more than is read of one, or because the file is damaged.
	ReasonLong    = "part-long"
	ReasonDamaged = "part-damaged"
)

// PartRead reports a reason that says only a part was read.
func PartRead(reason string) bool { return reason == ReasonLong || reason == ReasonDamaged }

// DocPassage is one passage as it is stored.
type DocPassage struct {
	ID        int64
	N         int
	Page      int
	FirstLine int
	LastLine  int
	Text      string
}

// IndexedPassage is a stored passage with its document, and its vector when
// it was made by the model asked for.
type IndexedPassage struct {
	DocPassage

	Path   string
	Vector []float32
}

// IndexedDocuments lists the documents in the passage index, and how many of
// each one's passages carry a vector made by model.
func (d *DB) IndexedDocuments(model string) ([]IndexedDocument, error) {
	rows, err := d.sql().Query(`
		SELECT i.id, i.path, i.size, i.modified, i.reason,
		       (SELECT COUNT(*) FROM doc_passages p WHERE p.doc_id = i.id),
		       (SELECT COUNT(*) FROM doc_passages p WHERE p.doc_id = i.id
		              AND p.model = ? AND p.embedding IS NOT NULL),
		       (SELECT COALESCE(MAX(page), 0) FROM doc_passages p WHERE p.doc_id = i.id)
		FROM doc_index i ORDER BY i.id`, model)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var out []IndexedDocument

	for rows.Next() {
		var (
			doc      IndexedDocument
			modified string
		)

		if err := rows.Scan(&doc.ID, &doc.Path, &doc.Size, &modified, &doc.Reason, &doc.Passages, &doc.Embedded, &doc.Pages); err != nil {
			return nil, err
		}

		doc.Modified, _ = time.Parse(time.RFC3339Nano, modified)

		out = append(out, doc)
	}

	return out, rows.Err()
}

/*
 * IndexDocument stores a document's passages in place of what it held
 * before, in one transaction: a document is never half old and half new.
 * id is the document's row when it is already in the index, 0 for a new one;
 * the row's id is returned. The passages carry no vector yet.
 */
func (d *DB) IndexDocument(id int64, path string, size int64, modified time.Time, passages []DocPassage) (int64, error) {
	return d.IndexDocumentWhy(id, path, size, modified, passages, "")
}

// IndexDocumentWhy is IndexDocument with the reason it holds what it holds
// (one of the Reason words, empty for a document read fine).
func (d *DB) IndexDocumentWhy(id int64, path string, size int64, modified time.Time, passages []DocPassage, reason string) (int64, error) {
	tx, err := d.sql().Begin()
	if err != nil {
		return 0, err
	}

	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	stamp := modified.UTC().Format(time.RFC3339Nano)

	if id == 0 {
		res, err := tx.Exec(`INSERT INTO doc_index (path, size, modified, indexed_at, reason) VALUES (?, ?, ?, ?, ?)`,
			d.seal(path), size, stamp, now, reason)
		if err != nil {
			return 0, fmt.Errorf("indexing a document: %w", err)
		}

		if id, err = res.LastInsertId(); err != nil {
			return 0, err
		}
	} else {
		res, err := tx.Exec(`UPDATE doc_index SET size = ?, modified = ?, indexed_at = ?, reason = ? WHERE id = ?`,
			size, stamp, now, reason, id)
		if err != nil {
			return 0, fmt.Errorf("indexing a document again: %w", err)
		}

		if n, _ := res.RowsAffected(); n == 0 {
			return 0, fmt.Errorf("document %d is no longer in the index", id)
		}

		if _, err := tx.Exec(`DELETE FROM doc_passages WHERE doc_id = ?`, id); err != nil {
			return 0, err
		}
	}

	for _, p := range passages {
		if _, err := tx.Exec(`
			INSERT INTO doc_passages (doc_id, n, page, first_line, last_line, text)
			VALUES (?, ?, ?, ?, ?, ?)`,
			id, p.N, p.Page, p.FirstLine, p.LastLine, d.seal(p.Text)); err != nil {
			return 0, fmt.Errorf("storing a passage: %w", err)
		}
	}

	return id, tx.Commit()
}

// DocumentPassages is one document's passages in their order, for showing
// it.
func (d *DB) DocumentPassages(id int64) ([]DocPassage, error) {
	rows, err := d.sql().Query(`
		SELECT id, n, page, first_line, last_line, text FROM doc_passages
		WHERE doc_id = ? ORDER BY n, id`, id)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var out []DocPassage

	for rows.Next() {
		var p DocPassage

		if err := rows.Scan(&p.ID, &p.N, &p.Page, &p.FirstLine, &p.LastLine, &p.Text); err != nil {
			return nil, err
		}

		out = append(out, p)
	}

	return out, rows.Err()
}

// ForgetIndexedDocument takes a document and its passages out of the index.
func (d *DB) ForgetIndexedDocument(id int64) error {
	tx, err := d.sql().Begin()
	if err != nil {
		return err
	}

	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM doc_passages WHERE doc_id = ?`, id); err != nil {
		return err
	}

	if _, err := tx.Exec(`DELETE FROM doc_index WHERE id = ?`, id); err != nil {
		return err
	}

	return tx.Commit()
}

// PassagesToEmbed is at most most passages with no vector made by model,
// in the order they were stored, those of the documents in later last.
func (d *DB) PassagesToEmbed(model string, most int, later ...int64) ([]DocPassage, error) {
	last := "NULL"

	if len(later) > 0 {
		ids := make([]string, len(later))
		for i, id := range later {
			ids[i] = strconv.FormatInt(id, 10)
		}

		last = "doc_id IN (" + strings.Join(ids, ",") + ")"
	}

	return d.passagesToEmbed("", last, []any{model, refusedPrefix + model, most})
}

func (d *DB) passagesToEmbed(only, last string, args []any) ([]DocPassage, error) {
	rows, err := d.sql().Query(`
		SELECT id, n, page, first_line, last_line, text FROM doc_passages
		WHERE `+only+`(embedding IS NULL OR model <> ?) AND model <> ?
		ORDER BY `+last+`, id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var out []DocPassage

	for rows.Next() {
		var p DocPassage

		if err := rows.Scan(&p.ID, &p.N, &p.Page, &p.FirstLine, &p.LastLine, &p.Text); err != nil {
			return nil, err
		}

		out = append(out, p)
	}

	return out, rows.Err()
}

// PassagesOfToEmbed is PassagesToEmbed of one document.
func (d *DB) PassagesOfToEmbed(doc int64, model string, most int) ([]DocPassage, error) {
	return d.passagesToEmbed(`doc_id = ? AND `, "NULL", []any{doc, model, refusedPrefix + model, most})
}

// CountPassagesToEmbed is how many passages have no vector made by model.
func (d *DB) CountPassagesToEmbed(model string) (int, error) {
	var n int

	err := d.sql().QueryRow(`SELECT COUNT(*) FROM doc_passages WHERE (embedding IS NULL OR model <> ?) AND model <> ?`,
		model, refusedPrefix+model).Scan(&n)

	return n, err
}

/*
 * SetPassageVector keeps a passage's vector and the model that made it. A
 * passage whose document was read again since (its row is gone) is simply
 * not there to update, which is not an error: the new passages are embedded
 * in their turn.
 */
func (d *DB) SetPassageVector(id int64, model string, vector []float32) error {
	_, err := d.sql().Exec(`UPDATE doc_passages SET model = ?, embedding = ? WHERE id = ?`,
		model, d.sealBlob(EncodeVector(vector)), id)

	return err
}

// IndexedPassages is every passage in the index with its document's path,
// each with its vector when the vector was made by model.
func (d *DB) IndexedPassages(model string) ([]IndexedPassage, error) {
	rows, err := d.sql().Query(`
		SELECT p.id, p.n, p.page, p.first_line, p.last_line, p.text, i.path,
		       CASE WHEN p.model = ? THEN p.embedding END
		FROM doc_passages p JOIN doc_index i ON i.id = p.doc_id
		ORDER BY p.id`, model)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var out []IndexedPassage

	for rows.Next() {
		var (
			p    IndexedPassage
			blob []byte
		)

		if err := rows.Scan(&p.ID, &p.N, &p.Page, &p.FirstLine, &p.LastLine, &p.Text, &p.Path, &blob); err != nil {
			return nil, err
		}

		if len(blob) > 0 {
			v, err := DecodeVector(blob)
			if err != nil {
				return nil, fmt.Errorf("passage %d: %w", p.ID, err)
			}

			p.Vector = v
		}

		out = append(out, p)
	}

	return out, rows.Err()
}

// IndexGeneration says when the passage index last changed: Documents
// when a document or a passage came or went, Vectors when a passage was
// embedded (or set aside).
type IndexGeneration struct {
	Documents, Vectors int64
}

// PassageIndexGeneration is the index's generation (triggers on both tables
// raise it), so a copy kept in memory knows when it is stale. One row read:
// it costs the same with a million passages as with one.
func (d *DB) PassageIndexGeneration() (IndexGeneration, error) {
	var g IndexGeneration

	err := d.sql().QueryRow(`SELECT generation, vectors FROM doc_index_state WHERE id = 1`).Scan(&g.Documents, &g.Vectors)

	return g, err
}

// refusedPrefix marks, in the model column, a passage the model refused: it
// is not asked for again until its document is read again (new rows).
const refusedPrefix = "refused:"

// SetPassageRefused sets a passage aside for model.
func (d *DB) SetPassageRefused(id int64, model string) error {
	_, err := d.sql().Exec(`UPDATE doc_passages SET model = ?, embedding = NULL WHERE id = ?`, refusedPrefix+model, id)

	return err
}
