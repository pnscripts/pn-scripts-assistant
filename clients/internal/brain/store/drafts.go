package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

/*
 * Replies waiting for their owner's yes.
 *
 * The assistant may write as many drafts as it likes — writing one sends
 * nothing — and none of them leaves until its owner sends that one, as it
 * stands. Sent and discarded drafts are kept as a record for a month and
 * then let go.
 */

// Draft states.
const (
	DraftWaiting   = "waiting"
	DraftSent      = "sent"
	DraftDiscarded = "discarded"
	DraftFailed    = "failed"

	// DraftUnconfirmed was given to the mail server whole, which never said
	// whether it took it: it may have been sent.
	DraftUnconfirmed = "unconfirmed"

	// A claimed draft; the second is one that was unconfirmed before.
	draftSending   = "sending"
	draftResending = "resending"
)

// Sending reports a draft that is being sent now.
func (d Draft) Sending() bool { return d.Status == draftSending || d.Status == draftResending }

// Draft is one message waiting to be sent.
type Draft struct {
	ID      int64  `json:"id"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`

	// Answers is the message it replies to, as its owner would recognise
	// it: "Anna Petrova <anna@example.com> — Offer for March, 3 May".
	Answers string `json:"answers,omitempty"`

	// Warning is the scam check's verdict on the message it answers, when
	// that verdict warned.
	Warning string `json:"warning,omitempty"`

	// AnswersKey names the message it answers (maildesk.Key), when known.
	AnswersKey string `json:"answers_key,omitempty"`

	Status    string     `json:"status"`
	Note      string     `json:"note,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	SentAt    *time.Time `json:"sent_at,omitempty"`
}

// ErrNoDraft is a draft that is not there, or no longer waiting.
var ErrNoDraft = errors.New("there is no such draft waiting")

// AddDraft keeps a new draft, waiting.
func (d *DB) AddDraft(to, subject, body, answers, warning string) (Draft, error) {
	return d.AddDraftAnswering(to, subject, body, answers, "", warning)
}

// AddDraftAnswering keeps a new draft that answers the message key names,
// in one statement with the draft.
func (d *DB) AddDraftAnswering(to, subject, body, answers, key, warning string) (Draft, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return Draft{}, errors.New("a draft needs somebody to send it to")
	}

	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339Nano)

	res, err := d.sql().Exec(`
		INSERT INTO mail_drafts (to_addr, subject, body, answers, warning, status, created_at, updated_at, answers_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.seal(to), d.seal(subject), d.seal(body), d.seal(answers), d.seal(warning), DraftWaiting, stamp, stamp, key)
	if err != nil {
		return Draft{}, fmt.Errorf("keeping the draft: %w", err)
	}

	id, _ := res.LastInsertId()

	d.forgetOldDrafts(now)

	return Draft{ID: id, To: to, Subject: subject, Body: body, Answers: answers, Warning: warning, AnswersKey: key,
		Status: DraftWaiting, CreatedAt: now, UpdatedAt: now}, nil
}

const draftColumns = `id, to_addr, subject, body, answers, warning, status, note, created_at, updated_at, sent_at, answers_key`

func scanDraft(row interface{ Scan(...any) error }) (Draft, error) {
	var (
		dr               Draft
		created, updated string
		sent             sql.NullString
	)

	if err := row.Scan(&dr.ID, &dr.To, &dr.Subject, &dr.Body, &dr.Answers, &dr.Warning, &dr.Status, &dr.Note,
		&created, &updated, &sent, &dr.AnswersKey); err != nil {
		return Draft{}, err
	}

	dr.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	dr.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)

	if sent.Valid {
		if at, err := time.Parse(time.RFC3339Nano, sent.String); err == nil {
			dr.SentAt = &at
		}
	}

	return dr, nil
}

// Draft is one draft, in whatever state.
func (d *DB) Draft(id int64) (Draft, error) {
	if err := d.settleStopped(); err != nil {
		return Draft{}, err
	}

	dr, err := scanDraft(d.sql().QueryRow(`SELECT `+draftColumns+` FROM mail_drafts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, ErrNoDraft
	}

	return dr, err
}

// Drafts lists drafts in one state, or all with "", newest first.
func (d *DB) Drafts(status string, limit int) ([]Draft, error) {
	if limit <= 0 {
		limit = 100
	}

	if err := d.settleStopped(); err != nil {
		return nil, err
	}

	query := `SELECT ` + draftColumns + ` FROM mail_drafts`
	args := []any{}

	if status != "" {
		query += ` WHERE status = ?`
		args = append(args, status)
	}

	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := d.sql().Query(query, args...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	out := []Draft{}

	for rows.Next() {
		dr, err := scanDraft(rows)
		if err != nil {
			return nil, err
		}

		out = append(out, dr)
	}

	return out, rows.Err()
}

// ChangeDraft rewrites a waiting draft.
func (d *DB) ChangeDraft(id int64, to, subject, body string) (Draft, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return Draft{}, errors.New("a draft needs somebody to send it to")
	}

	res, err := d.sql().Exec(`
		UPDATE mail_drafts SET to_addr = ?, subject = ?, body = ?, updated_at = ?
		WHERE id = ? AND status IN (?, ?, ?)`,
		d.seal(to), d.seal(subject), d.seal(body), time.Now().UTC().Format(time.RFC3339Nano),
		id, DraftWaiting, DraftFailed, DraftUnconfirmed)
	if err != nil {
		return Draft{}, err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return Draft{}, ErrNoDraft
	}

	return d.Draft(id)
}

/*
 * SetDraftStatus records what became of a draft: sent, discarded, or failed
 * with the reason. Only a waiting or failed draft can change, so a draft is
 * never sent twice by two presses.
 */
func (d *DB) SetDraftStatus(id int64, status, note string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)

	var sent any
	if status == DraftSent {
		sent = now
	}

	res, err := d.sql().Exec(`
		UPDATE mail_drafts SET status = ?, note = ?, updated_at = ?, sent_at = ?
		WHERE id = ? AND status IN (?, ?, ?)`,
		status, d.seal(note), now, sent, id, DraftWaiting, DraftFailed, DraftUnconfirmed)
	if err != nil {
		return err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoDraft
	}

	if status == DraftSent || status == DraftDiscarded {
		d.forgetDraftFiles(id)
	}

	return nil
}

// ErrMayHaveGone is a draft whose last sending nobody confirmed, claimed by
// somebody who was not asked about sending it again.
var ErrMayHaveGone = errors.New("the draft may have been sent already")

// ErrBeingSent is a draft that another yes is sending, or was when the
// program stopped: how that ends is not known yet.
var ErrBeingSent = fmt.Errorf("the draft is being sent already: %w", ErrNoDraft)

// Stopped is the note of a draft whose sending a program began and did not
// live to finish.
const Stopped = "the program stopped while it was being sent"

/*
 * settleStopped takes a draft left "sending" for ten minutes, far longer than
 * any server takes to answer, for one that nobody confirmed: the program
 * stopped half way, and how far the message got is not known.
 */
func (d *DB) settleStopped() error {
	old := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339Nano)

	var any int
	if err := d.sql().QueryRow(`SELECT EXISTS (SELECT 1 FROM mail_drafts WHERE status IN (?, ?) AND updated_at < ?)`,
		draftSending, draftResending, old).Scan(&any); err != nil || any == 0 {
		return err
	}

	_, err := d.sql().Exec(`UPDATE mail_drafts SET status = ?, note = ? WHERE status IN (?, ?) AND updated_at < ?`,
		DraftUnconfirmed, d.seal(Stopped), draftSending, draftResending, old)

	return err
}

/*
 * ClaimDraftOnce is ClaimDraft for a yes that was given to a sending and not
 * to a second one: a draft that may have gone already is not claimed, unless
 * tried is the moment of that very try (its UpdatedAt), which whoever said
 * yes was then told of. In the one statement that claims it: another yes may
 * be sending it at this moment.
 */
func (d *DB) ClaimDraftOnce(id int64, tried string) (Draft, error) {
	if err := d.settleStopped(); err != nil {
		return Draft{}, err
	}

	res, err := d.sql().Exec(`
		UPDATE mail_drafts SET status = CASE status WHEN ? THEN ? ELSE ? END, updated_at = ?
		WHERE id = ? AND (status IN (?, ?) OR (status = ? AND updated_at = ?))`,
		DraftUnconfirmed, draftResending, draftSending, time.Now().UTC().Format(time.RFC3339Nano),
		id, DraftWaiting, DraftFailed, DraftUnconfirmed, tried)
	if err != nil {
		return Draft{}, err
	}

	dr, err := d.Draft(id)
	if err != nil {
		return Draft{}, err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		if dr.Status == DraftUnconfirmed {
			return Draft{}, ErrMayHaveGone
		}

		if dr.Sending() {
			return Draft{}, ErrBeingSent
		}

		return Draft{}, ErrNoDraft
	}

	return dr, nil
}

// Tried is when a draft that may have gone was tried, for ClaimDraftOnce;
// empty for any other.
func (d Draft) Tried() string {
	if d.Status != DraftUnconfirmed {
		return ""
	}

	return d.UpdatedAt.UTC().Format(time.RFC3339Nano)
}

// ClaimDraft marks a draft as being sent, so a second press finds nothing
// to send. It returns the draft as it was claimed. One that may have gone is
// claimed too: whoever asks was told so.
func (d *DB) ClaimDraft(id int64) (Draft, error) {
	if err := d.settleStopped(); err != nil {
		return Draft{}, err
	}

	now := time.Now().UTC()

	res, err := d.sql().Exec(`
		UPDATE mail_drafts SET status = CASE status WHEN ? THEN ? ELSE ? END, updated_at = ?
		WHERE id = ? AND status IN (?, ?, ?)`,
		DraftUnconfirmed, draftResending, draftSending, now.Format(time.RFC3339Nano), id, DraftWaiting, DraftFailed, DraftUnconfirmed)
	if err != nil {
		return Draft{}, err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return Draft{}, ErrNoDraft
	}

	return d.Draft(id)
}

// SentDraft and FailedDraft finish a claimed draft.
func (d *DB) SentDraft(id int64, note string) error { return d.finishDraft(id, DraftSent, note) }

/*
 * FailedDraft is a try that surely did not go. A draft that was unconfirmed
 * before stays so, whatever came of the later try: the first may have gone.
 * Its note then has two lines, what happened first and what happened now.
 */
func (d *DB) FailedDraft(id int64, note string) error {
	if dr, err := d.Draft(id); err == nil && dr.Status == draftResending {
		first, _, _ := strings.Cut(dr.Note, "\n")

		return d.finishDraft(id, DraftUnconfirmed, first+"\n"+strings.Join(strings.Fields(note), " "))
	}

	return d.finishDraft(id, DraftFailed, note)
}

// NotArrived is the person saying that an unconfirmed draft did not go: they
// looked, or asked. It waits again like any other.
func (d *DB) NotArrived(id int64) error {
	res, err := d.sql().Exec(`UPDATE mail_drafts SET status = ?, note = '', updated_at = ? WHERE id = ? AND status = ?`,
		DraftWaiting, time.Now().UTC().Format(time.RFC3339Nano), id, DraftUnconfirmed)
	if err != nil {
		return err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoDraft
	}

	return nil
}

// UnconfirmedDraft finishes a claimed draft nobody confirmed.
func (d *DB) UnconfirmedDraft(id int64, note string) error {
	return d.finishDraft(id, DraftUnconfirmed, note)
}

func (d *DB) finishDraft(id int64, status, note string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)

	var sent any
	if status == DraftSent {
		sent = now
	}

	_, err := d.sql().Exec(`UPDATE mail_drafts SET status = ?, note = ?, updated_at = ?, sent_at = ?
		WHERE id = ? AND status IN (?, ?)`, status, d.seal(note), now, sent, id, draftSending, draftResending)

	if err == nil && status == DraftSent {
		d.forgetDraftFiles(id)
	}

	return err
}

// forgetOldDrafts lets sent and discarded drafts go after a month, and the
// files of a draft that is sent or let go at once.
func (d *DB) forgetOldDrafts(now time.Time) {
	_, _ = d.sql().Exec(`DELETE FROM mail_drafts WHERE status IN (?, ?) AND updated_at < ?`,
		DraftSent, DraftDiscarded, now.AddDate(0, -1, 0).Format(time.RFC3339Nano))
	_, _ = d.sql().Exec(`DELETE FROM mail_draft_files WHERE draft_id NOT IN
		(SELECT id FROM mail_drafts WHERE status IN (?, ?, ?, ?, ?))`, DraftWaiting, DraftFailed, DraftUnconfirmed, draftSending, draftResending)
}
