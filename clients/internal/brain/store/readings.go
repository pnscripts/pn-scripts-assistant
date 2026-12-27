package store

import (
	"fmt"
	"strings"
	"time"
)

/*
 * Readings: one pass over one place, and everything it said.
 *
 * A document says several things, and each becomes a lesson of its own
 * under the same source. Before 1.6 nothing said which lessons were one
 * reading, so every new fact of a place retired every other fact of that
 * place, and a document read once was remembered as its last line (review
 * of interface 2.0 step 3, 06.12.2026).
 *
 * A reading is numbered by the id of its first lesson: lessons.reading holds
 * that id for the others and stays NULL for the first, so COALESCE(reading,
 * id) is the reading of any lesson, and every lesson written before readings
 * were numbered is a reading of its own. A fact carries the reading that last
 * said it (knowledge_facts.reading); NULL is older than any numbered reading.
 */

// ReadingFact is a believed fact of one place, with the words the place said
// for it: its own for a fact read there, the words its person corrected for a
// correction (CorrectedFrom), so a reading can tell whether it still says them.
type ReadingFact struct {
	ID      int64
	Source  string
	Content string
	Said    string
}

// AddLessonOfReading records a lesson as part of a reading: 0 starts a new
// one (its own id), anything else is the id of the reading's first lesson.
//
// In the one statement that writes the lesson: a person deciding it the
// moment it appears must never see it as a reading of its own.
func (d *DB) AddLessonOfReading(conversationID int64, content, status, confidence, source string, reading int64) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)

	res, err := d.sql().Exec(
		`INSERT INTO lessons (conversation_id, content, status, confidence, source, created_at, updated_at, reading)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		nullifyID(conversationID), d.seal(content), status, nullify(confidence), nullify(source), now, now,
		nullifyID(reading),
	)
	if err != nil {
		return 0, fmt.Errorf("recording lesson: %w", err)
	}

	return res.LastInsertId()
}

// NewLesson is one line of a reading, to be recorded.
type NewLesson struct {
	Content    string
	Status     string
	Confidence string
}

// AddReading records every line of one reading of a place in one
// transaction, numbered by the first, and takes the place off the list of
// those to read again (ReadAgainDone): nobody sees part of a reading.
func (d *DB) AddReading(source string, lines []NewLesson) ([]int64, error) {
	tx, err := d.sql().Begin()
	if err != nil {
		return nil, err
	}

	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)
	ids := make([]int64, 0, len(lines))

	var reading int64

	for _, l := range lines {
		res, err := tx.Exec(
			`INSERT INTO lessons (content, status, confidence, source, created_at, updated_at, reading)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			d.seal(l.Content), l.Status, nullify(l.Confidence), nullify(source), now, now, nullifyID(reading))
		if err != nil {
			return nil, fmt.Errorf("recording lesson: %w", err)
		}

		id, err := res.LastInsertId()
		if err != nil {
			return nil, err
		}

		if reading == 0 {
			reading = id
		}

		ids = append(ids, id)
	}

	if _, err := tx.Exec(`DELETE FROM read_again WHERE source = ?`, source); err != nil {
		return nil, err
	}

	return ids, tx.Commit()
}

// DeclineLesson records its person's no to a line: rejected, and marked as
// theirs, so a reading of the same place does not ask it again (a lesson
// is rejected for other reasons too: already known, its file gone).
func (d *DB) DeclineLesson(id int64) error {
	_, err := d.sql().Exec(`UPDATE lessons SET status = 'rejected', declined = 1, updated_at = ? WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339), id)

	return err
}

// Declined is every line of a place its person said no to.
func (d *DB) Declined(source string) ([]string, error) {
	return d.wordings(`SELECT content FROM lessons WHERE source = ? AND declined = 1`, source)
}

// ReadingOf is the reading a lesson belongs to.
func (d *DB) ReadingOf(lessonID int64) (int64, error) {
	var reading int64

	err := d.sql().QueryRow(`SELECT COALESCE(reading, id) FROM lessons WHERE id = ?`, lessonID).Scan(&reading)

	return reading, err
}

// NewestReading is the latest reading of a place, 0 when it was never read.
func (d *DB) NewestReading(source string) (int64, error) {
	var reading int64

	err := d.sql().QueryRow(
		`SELECT COALESCE(MAX(COALESCE(reading, id)), 0) FROM lessons WHERE source = ?`, source).Scan(&reading)

	return reading, err
}

// SaidInReading is every line one reading of a place said, whatever became
// of it: waiting for a person, kept, or turned away as already known.
func (d *DB) SaidInReading(source string, reading int64) ([]string, error) {
	rows, err := d.sql().Query(
		`SELECT content FROM lessons WHERE source = ? AND COALESCE(reading, id) = ?`, source, reading)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []string{}

	for rows.Next() {
		var content string

		if err := rows.Scan(&content); err != nil {
			return nil, err
		}

		out = append(out, content)
	}

	return out, rows.Err()
}

// FactsBeforeReading is every fact of a place still believed that an earlier
// reading said, its person's corrections of them included.
func (d *DB) FactsBeforeReading(source string, reading int64) ([]ReadingFact, error) {
	rows, err := d.sql().Query(`
		SELECT id, COALESCE(source,''), content FROM knowledge_facts
		WHERE (source = ? OR source = ?) AND COALESCE(reading, 0) < ?
		  AND superseded_by IS NULL AND retired_at IS NULL`,
		source, CorrectedFrom+source, reading)
	if err != nil {
		return nil, err
	}

	out := []ReadingFact{}

	for rows.Next() {
		var f ReadingFact

		if err := rows.Scan(&f.ID, &f.Source, &f.Content); err != nil {
			rows.Close()

			return nil, err
		}

		f.Said = f.Content
		out = append(out, f)
	}

	rows.Close()

	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range out {
		if out[i].Source == source {
			continue
		}

		said, err := d.correctedRoot(out[i].ID, source)
		if err != nil {
			return nil, err
		}

		out[i].Said = said
	}

	return out, nil
}

// correctedRoot is what the place said before its person corrected it, once
// or several times: the first fact of the place behind a correction.
func (d *DB) correctedRoot(id int64, source string) (string, error) {
	// Bounded: a chain of corrections is a person's, a few long at most.
	for range 64 {
		var (
			older   int64
			from    string
			content string
		)

		err := d.sql().QueryRow(`
			SELECT id, COALESCE(source,''), content FROM knowledge_facts
			WHERE superseded_by = ? AND why_retired = ? ORDER BY id DESC LIMIT 1`,
			id, CorrectedOnTheScreen).Scan(&older, &from, &content)
		if err != nil {
			// Nothing behind it: no wording of the place to compare with.
			return "", nil
		}

		if from == source {
			return content, nil
		}

		id = older
	}

	return "", nil
}

// CarryToReading records that a newer reading still says a fact.
func (d *DB) CarryToReading(factID, reading int64) error {
	_, err := d.sql().Exec(`
		UPDATE knowledge_facts SET reading = ?
		WHERE id = ? AND COALESCE(reading, 0) < ?`, reading, factID, reading)

	return err
}

// ForgottenWordings is every wording its person forgot from one place: what a
// reading of that place must not bring back.
func (d *DB) ForgottenWordings(source string) ([]string, error) {
	return d.wordings(`SELECT content FROM knowledge_facts WHERE source = ? AND why_retired = ?`,
		source, ForgottenOnTheScreen)
}

/*
 * ReadBefore is every wording a place has said that became a fact before:
 * still believed, or retired by a later reading of it. Not one forgotten or
 * corrected by its person, and not one whose place was gone.
 *
 * For a document outside the knowledge folder, a line a person already said
 * yes to from that same file is not asked again.
 */
//
// Nor one that went with another office: a document of this one by the same
// name is another document.
func (d *DB) ReadBefore(source string) ([]string, error) {
	why, err := d.WhyOfficeTookBack()
	if err != nil {
		return nil, err
	}

	return d.wordings(`
		SELECT content FROM knowledge_facts
		WHERE source = ? AND promoted_from_lesson_id IS NOT NULL
		  AND ((retired_at IS NULL AND superseded_by IS NULL) OR why_retired LIKE ? OR why_retired = ?)`,
		source, ReadAgainWhy+"%", why)
}

// OfficeTookBack begins why a fact was retired whose document the office took
// back, or that went with the office (WhyOfficeTookBack): it is believed
// again when the document comes back and still says it.
const OfficeTookBack = "its document went with the office"

// TakenBack is what was retired because of that in the office the library is
// of now, and came from what documents
// say, its person's corrections included, each with the words the document
// said for it.
func (d *DB) TakenBack() ([]ReadingFact, error) {
	why, err := d.WhyOfficeTookBack()
	if err != nil {
		return nil, err
	}

	rows, err := d.sql().Query(`
		SELECT id, COALESCE(source,''), content FROM knowledge_facts
		WHERE why_retired = ? AND superseded_by IS NULL AND (source LIKE 'reading:%' OR source LIKE ?)
		ORDER BY id`, why, CorrectedFrom+"reading:%")
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	out := []ReadingFact{}

	for rows.Next() {
		var f ReadingFact

		if err := rows.Scan(&f.ID, &f.Source, &f.Content); err != nil {
			return nil, err
		}

		f.Said = f.Content
		out = append(out, f)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows.Close()

	for i := range out {
		if place, corrected := strings.CutPrefix(out[i].Source, CorrectedFrom); corrected {
			if out[i].Said, err = d.correctedRoot(out[i].ID, place); err != nil {
				return nil, err
			}
		}
	}

	return out, nil
}

// GiveBack believes a fact again that TakenBack listed, or with still false
// says that its document came back without it.
func (d *DB) GiveBack(id int64, still bool) error {
	why, err := d.WhyOfficeTookBack()
	if err != nil {
		return err
	}

	now := time.Now().UTC().Format(time.RFC3339)

	if still {
		_, err := d.sql().Exec(`UPDATE knowledge_facts SET retired_at = NULL, why_retired = NULL, updated_at = ?
			WHERE id = ? AND why_retired = ?`, now, id, why)

		return err
	}

	_, err = d.sql().Exec(`UPDATE knowledge_facts SET why_retired = ?, updated_at = ? WHERE id = ? AND why_retired = ?`,
		ReadAgainWhy+"the office", now, id, why)

	return err
}

// WaitingSources is every place with a line that waits for its person.
func (d *DB) WaitingSources() ([]string, error) {
	return d.wordings(`SELECT DISTINCT source FROM lessons WHERE status = 'proposed' AND source <> ''`)
}

// DropWaiting takes the lines of a place that wait for its person away. Not
// their no: read again, the place asks again.
func (d *DB) DropWaiting(source string) error {
	_, err := d.sql().Exec(`UPDATE lessons SET status = 'rejected', updated_at = ? WHERE source = ? AND status = 'proposed'`,
		time.Now().UTC().Format(time.RFC3339), source)

	return err
}

// WaitingFrom is every line of a place still waiting for its person.
func (d *DB) WaitingFrom(source string) ([]string, error) {
	return d.wordings(`SELECT content FROM lessons WHERE source = ? AND status = 'proposed'`, source)
}

// ReadAgainWhy begins why a fact a newer reading no longer says was retired.
const ReadAgainWhy = "read again from "

func (d *DB) wordings(query string, args ...any) ([]string, error) {
	rows, err := d.sql().Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []string{}

	for rows.Next() {
		var content string

		if err := rows.Scan(&content); err != nil {
			return nil, err
		}

		out = append(out, content)
	}

	return out, rows.Err()
}

/*
 * ReadAgainDone: read_again lists the places whose facts an earlier version lost: every
 * fact of a reading retired the others of that same reading. Migration 44
 * fills it with each document that had a fact replaced by another of the same
 * place; SourcesSeenAt leaves them out, so the next pass reads each of them
 * once more, and ReadAgainDone takes it off the list when that reading begins.
 */
func (d *DB) ReadAgainDone(source string) error {
	_, err := d.sql().Exec(`DELETE FROM read_again WHERE source = ?`, source)

	return err
}

// ReadAgain puts a place on that list: a reading of it that was stopped
// before its end.
func (d *DB) ReadAgain(source string) error {
	_, err := d.sql().Exec(`INSERT OR IGNORE INTO read_again (source) VALUES (?)`, source)

	return err
}

// ReadAgainUnder puts every place whose name holds under on that list: what
// is there now is another's, however old its files are.
func (d *DB) ReadAgainUnder(under string) error {
	known, err := d.KnownSources(under)
	if err != nil {
		return err
	}

	for source := range known {
		if err := d.ReadAgain(source); err != nil {
			return err
		}
	}

	return nil
}

// WaitingToBeReadAgain is how many places are still on that list.
func (d *DB) WaitingToBeReadAgain() (int, error) {
	var n int

	err := d.sql().QueryRow(`SELECT COUNT(*) FROM read_again`).Scan(&n)

	return n, err
}

func readAgainSet(d *DB) (map[string]bool, error) {
	rows, err := d.sql().Query(`SELECT source FROM read_again`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]bool{}

	for rows.Next() {
		var source string

		if err := rows.Scan(&source); err != nil {
			return nil, err
		}

		out[source] = true
	}

	return out, rows.Err()
}

// SameWording is how two lines are compared: the words, not their case or
// the space around them.
func SameWording(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
