package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

/*
 * A document that changed.
 *
 * It is read again when it is not on the disk as it was when it was read
 * (ReadMarks). What it no longer says is not believed any more. A line its
 * person agreed to, or corrected, is not only taken away: a card asks
 * whether to keep it all the same (AskToKeep), and until they answer it is
 * not believed, because the document says something else by now. Until 2.0.9
 * a document was read once and never again, so a price of last year stayed
 * believed beside the new one, and nobody was asked about the new one.
 */

// Mark is a file as it was on the disk when it was read; the zero Mark is
// not known.
type Mark struct {
	Size     int64
	Modified time.Time
}

// Same is whether a file is as it was.
func (m Mark) Same(now Mark) bool { return m.Size == now.Size && m.Modified.Equal(now.Modified) }

// ReadMarks is every place read, as it was then. A place read before 2.0.10
// has none.
func (d *DB) ReadMarks() (map[string]Mark, error) {
	rows, err := d.sql().Query(`SELECT source, size, modified FROM read_marks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]Mark{}

	for rows.Next() {
		var (
			source, at string
			m          Mark
		)

		if err := rows.Scan(&source, &m.Size, &at); err != nil {
			return nil, err
		}

		if m.Modified, err = time.Parse(time.RFC3339Nano, at); err == nil {
			out[source] = m
		}
	}

	return out, rows.Err()
}

// SetReadMark keeps how a place was when it was read.
func (d *DB) SetReadMark(source string, m Mark) error { return setReadMark(d.sql(), source, m) }

func setReadMark(to interface {
	Exec(string, ...any) (sql.Result, error)
}, source string, m Mark) error {
	if m.Modified.IsZero() {
		_, err := to.Exec(`DELETE FROM read_marks WHERE source = ?`, source)

		return err
	}

	_, err := to.Exec(`INSERT INTO read_marks (source, size, modified) VALUES (?, ?, ?)
		ON CONFLICT(source) DO UPDATE SET size = excluded.size, modified = excluded.modified`,
		source, m.Size, m.Modified.UTC().Format(time.RFC3339Nano))

	return err
}

// Unsaid marks (as a lesson's confidence) the card that asks whether to keep
// a line its document no longer says.
const Unsaid = "unsaid"

// NoLongerSaid is why the memory such a card is about is not believed while
// the card waits.
const NoLongerSaid = "its document no longer says it"

// keptAnyway is the reading of a memory its person kept although its
// document no longer says it: later than any, so no reading takes it away.
const keptAnyway = int64(1) << 60

// Kept is whether its person kept it whatever its document says.
func (f ReadingFact) Kept() bool { return f.reading >= keptAnyway }

/*
 * AskToKeep stops believing a fact its document no longer says and puts up
 * the card that asks about it, in one step. The card is filed as its
 * person's (CorrectedFrom), so it is no line of any reading. False when the
 * fact was decided otherwise meanwhile.
 */
func (d *DB) AskToKeep(f ReadingFact) (bool, error) {
	tx, err := d.sql().Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)

	res, err := tx.Exec(`UPDATE knowledge_facts SET retired_at = ?, why_retired = ?, updated_at = ?
		WHERE id = ? AND superseded_by IS NULL AND (retired_at IS NULL OR why_retired = ?)`,
		now, NoLongerSaid, now, f.ID, OfficeTookBack)
	if err != nil {
		return false, err
	}

	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}

	if _, err := tx.Exec(`INSERT INTO lessons (content, status, confidence, source, created_at, updated_at, about_fact)
		VALUES (?, 'proposed', ?, ?, ?, ?, ?)`,
		d.seal(f.Content), Unsaid, CorrectedFrom+strings.TrimPrefix(f.Source, CorrectedFrom), now, now, f.ID); err != nil {
		return false, err
	}

	return true, tx.Commit()
}

// AskedToKeep is the facts of a place whose card waits.
func (d *DB) AskedToKeep(source string) ([]ReadingFact, error) {
	return d.readingFacts(source, `source IN (?, ?) AND why_retired = ? AND superseded_by IS NULL`,
		source, CorrectedFrom+source, NoLongerSaid)
}

/*
 * KeepAnyway is the yes on such a card: the line is believed again, as its
 * person's own and whatever the document says later. It goes with the
 * document, as a correction does. False when it was decided meanwhile.
 */
func (d *DB) KeepAnyway(lessonID int64) (int64, bool, error) {
	return d.endAsked(lessonID, "promoted", `retired_at = NULL, why_retired = NULL, reading = ?,
		source = CASE WHEN substr(source, 1, ?) = ? THEN source ELSE ? || source END`,
		keptAnyway, len(CorrectedFrom), CorrectedFrom, CorrectedFrom)
}

// LetGoByHand is why a memory is retired whose person let it go on such a
// card: said again by the document, it is asked about and not taken in.
const LetGoByHand = "let go by its person"

// LetGo is the no.
func (d *DB) LetGo(lessonID int64) error {
	_, _, err := d.endAsked(lessonID, "rejected", `why_retired = ?`, LetGoByHand)

	return err
}

// SaidAgain believes a fact again whose document says it again before its
// card was answered: there is nothing left to ask.
func (d *DB) SaidAgain(factID, reading int64) error {
	var lesson int64

	err := d.sql().QueryRow(`SELECT id FROM lessons WHERE about_fact = ? AND status = 'proposed'`, factID).Scan(&lesson)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	if err != nil {
		return err
	}

	_, _, err = d.endAsked(lesson, "rejected", `retired_at = NULL, why_retired = NULL, reading = ?`, reading)

	return err
}

// LetGoFor takes away the card about a fact whose document says it again,
// where it is not to be believed for that alone.
func (d *DB) LetGoFor(factID int64) error {
	var lesson int64

	err := d.sql().QueryRow(`SELECT id FROM lessons WHERE about_fact = ? AND status = 'proposed'`, factID).Scan(&lesson)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	if err != nil {
		return err
	}

	_, _, err = d.endAsked(lesson, "rejected", `why_retired = ?`, ReadAgainWhy+"its document")

	return err
}

func (d *DB) endAsked(lessonID int64, status, set string, args ...any) (int64, bool, error) {
	tx, err := d.sql().Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)

	var fact int64

	err = tx.QueryRow(`UPDATE lessons SET status = ?, updated_at = ?
		WHERE id = ? AND status = 'proposed' AND about_fact > 0 RETURNING about_fact`, status, now, lessonID).Scan(&fact)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}

	if err != nil {
		return 0, false, err
	}

	res, err := tx.Exec(`UPDATE knowledge_facts SET `+set+`, updated_at = ?
		WHERE id = ? AND why_retired = ? AND superseded_by IS NULL`, append(args, now, fact, NoLongerSaid)...)
	if err != nil {
		return 0, false, err
	}

	n, err := res.RowsAffected()
	if err != nil {
		return 0, false, err
	}

	return fact, n == 1, tx.Commit()
}

// CarryLesson makes a line that waits on a card part of a newer reading, which
// says it as well.
func (d *DB) CarryLesson(id, reading int64) error {
	_, err := d.sql().Exec(`UPDATE lessons SET reading = ? WHERE id = ? AND COALESCE(reading, id) < ?`, reading, id, reading)

	return err
}

// WaitingLines is the lines of a place on a card, by the card's number.
func (d *DB) WaitingLines(source string) (map[int64]string, error) {
	rows, err := d.sql().Query(`SELECT id, content FROM lessons WHERE source = ? AND status = 'proposed'`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[int64]string{}

	for rows.Next() {
		var (
			id      int64
			content string
		)

		if err := rows.Scan(&id, &content); err != nil {
			return nil, err
		}

		out[id] = content
	}

	return out, rows.Err()
}

// TurnedAway is a line that was not kept because memory held it already.
type TurnedAway struct {
	ID      int64
	Source  string
	Content string
	Reading int64

	// Holds is the memory that held it; 0 for one turned away before 2.0.10.
	Holds int64
}

// TurnAway rejects a lesson that memory holds already, and says in which
// memory: when that one goes with its document, this one is still said.
func (d *DB) TurnAway(lessonID, factID int64) error {
	_, err := d.sql().Exec(`UPDATE lessons SET status = 'rejected', about_fact = ?, updated_at = ? WHERE id = ?`,
		factID, time.Now().UTC().Format(time.RFC3339), lessonID)

	return err
}

// LinesTurnedAway is every line turned away and not by its person; with a
// source, only of that place.
func (d *DB) LinesTurnedAway(source ...string) ([]TurnedAway, error) {
	query, args := `SELECT id, COALESCE(source, ''), content, COALESCE(reading, id), about_fact FROM lessons
		WHERE status = 'rejected' AND COALESCE(declined, 0) = 0 AND COALESCE(confidence, '') <> ?`, []any{Unsaid}

	if len(source) == 1 {
		query += ` AND source = ?`
		args = append(args, source[0])
	}

	rows, err := d.sql().Query(query+` ORDER BY id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TurnedAway

	for rows.Next() {
		var l TurnedAway
		if err := rows.Scan(&l.ID, &l.Source, &l.Content, &l.Reading, &l.Holds); err != nil {
			return nil, err
		}

		out = append(out, l)
	}

	return out, rows.Err()
}

/*
 * HandOver makes a memory that goes with its place the memory of another
 * place that says the same, in one step: it is believed all the while. False
 * when it was not believed any more.
 */
func (d *DB) HandOver(factID int64, to TurnedAway, category string) (bool, error) {
	tx, err := d.sql().Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)

	res, err := tx.Exec(`UPDATE knowledge_facts SET source = ?, content = ?, category = ?, reading = ?, promoted_from_lesson_id = ?, updated_at = ?
		WHERE id = ? AND retired_at IS NULL AND superseded_by IS NULL`,
		to.Source, d.seal(to.Content), category, to.Reading, to.ID, now, factID)
	if err != nil {
		return false, err
	}

	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}

	if _, err := tx.Exec(`UPDATE lessons SET status = 'promoted', about_fact = 0, updated_at = ? WHERE id = ?`, now, to.ID); err != nil {
		return false, err
	}

	return true, tx.Commit()
}

/*
 * What a person decided about a memory, by its words: corrected, forgotten,
 * said no to, or let go when its document changed. It is theirs, whatever
 * document says the words next (package learning, theirword.go).
 */
const (
	turnedDownFacts   = `why_retired IN ('` + CorrectedOnTheScreen + `', '` + ForgottenOnTheScreen + `', '` + LetGoByHand + `') AND COALESCE(source, '') NOT LIKE '` + putAway + `%'`
	turnedDownLessons = `declined = 1 AND COALESCE(source, '') NOT LIKE '` + putAway + `%'`
)

// TurnedDown is every wording a person turned down, of what is here now: not
// of an office that was left.
func (d *DB) TurnedDown() ([]string, error) {
	return d.wordings(`SELECT content FROM knowledge_facts WHERE ` + turnedDownFacts + `
		UNION ALL SELECT content FROM lessons WHERE ` + turnedDownLessons)
}

// TurnedDownAsOf changes whenever TurnedDown does, and opens nothing sealed.
func (d *DB) TurnedDownAsOf() (string, error) {
	var asOf string

	err := d.sql().QueryRow(`SELECT
		(SELECT COUNT(*) || '/' || COALESCE(SUM(id), 0) || '/' || COALESCE(MAX(updated_at), '') FROM knowledge_facts WHERE ` + turnedDownFacts + `) || '|' ||
		(SELECT COUNT(*) || '/' || COALESCE(SUM(id), 0) || '/' || COALESCE(MAX(updated_at), '') FROM lessons WHERE ` + turnedDownLessons + `)`).Scan(&asOf)

	return asOf, err
}

/*
 * HeldElsewhere is the lines of a place that are on record as held by a
 * memory (TurnAway): with the number of one still believed, and apart from
 * them those whose memory its person corrected or forgot. Not one they let
 * go: that was no word against the line, only that no document said it.
 */
func (d *DB) HeldElsewhere(source string) (held map[string]int64, turnedDown []string, err error) {
	rows, err := d.sql().Query(`
		SELECT l.content, f.id, f.retired_at IS NULL AND f.superseded_by IS NULL, COALESCE(f.why_retired, '')
		FROM lessons l JOIN knowledge_facts f ON f.id = l.about_fact
		WHERE l.source = ? AND l.status = 'rejected' AND l.about_fact > 0 AND COALESCE(l.confidence, '') <> ?
		ORDER BY l.id`, source, Unsaid)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	held = map[string]int64{}

	for rows.Next() {
		var (
			content, why string
			fact         int64
			believed     bool
		)

		if err := rows.Scan(&content, &fact, &believed, &why); err != nil {
			return nil, nil, err
		}

		switch {
		case believed:
			held[content] = fact
		case why == CorrectedOnTheScreen, why == ForgottenOnTheScreen:
			turnedDown = append(turnedDown, content)
		}
	}

	return held, turnedDown, rows.Err()
}
