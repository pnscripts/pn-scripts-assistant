package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/redact"
)

/*
 * What the assistant did, and why — kept so the question can be asked later.
 *
 * The conversation already holds what a tool returned, mixed in with
 * everything else that was said, and a task keeps its own steps. Neither
 * answers the question somebody actually has the next morning: what did it
 * do on my machine yesterday, what was it asked that made it do that, and did
 * anything leave. A deed is one call with exactly those answers beside it.
 */

// Deed is one call the assistant made, put to its owner, or refused.
//
// SummaryBG is the summary in Bulgarian, for a page in Bulgarian: the card
// the approval showed, or the tool's own words. Empty when there is none.
type Deed struct {
	ID             int64     `json:"id"`
	ConversationID int64     `json:"conversation_id,omitempty"`
	TaskID         int64     `json:"task_id,omitempty"`
	TaskName       string    `json:"task_name,omitempty"`
	Tool           string    `json:"tool"`
	Summary        string    `json:"summary"`
	SummaryBG      string    `json:"summary_bg,omitempty"`
	Asked          string    `json:"asked,omitempty"`
	Request        string    `json:"request,omitempty"`
	Result         string    `json:"result,omitempty"`
	Specialist     string    `json:"specialist,omitempty"`
	Model          string    `json:"model,omitempty"`
	ModelWhy       string    `json:"model_why,omitempty"`
	Outcome        string    `json:"outcome"`
	Level          string    `json:"level,omitempty"`
	Changes        bool      `json:"changes_something"`
	Leaves         string    `json:"leaves,omitempty"`
	Millis         int64     `json:"millis"`
	CreatedAt      time.Time `json:"created_at"`

	// AskedBy is the program that asked, by the name it gave itself, for
	// a question put through the MCP server (package otherprograms). Empty for
	// everything asked at the desk.
	AskedBy string `json:"asked_by,omitempty"`

	// DecidedOn is where its yes or no was given when that was not at this
	// computer: DecidedOnDevice for a paired device (the Memory screen says
	// "approved from the phone"). Empty for everything decided here, and for
	// everything nobody was asked about. Written in the same statement as
	// the row, never afterwards.
	DecidedOn string `json:"decided_on,omitempty"`

	// Touched is the file a call changed when the program kept its previous
	// version first (package undo), so the row can offer to put it back.
	// Sealed; not sent with the record other programs read.
	Touched string `json:"-"`

	// InvocationID is the question this deed is of, asked or decided; zero
	// for a call nobody was asked about.
	InvocationID int64 `json:"-"`
}

// DecidedOnDevice marks a deed whose question was answered on a paired
// device rather than at this computer.
const DecidedOnDevice = "device"

// How much of a call's arguments, result and request is kept: enough to
// recognise, not a second copy of the conversation.
const (
	deedAskedLimit   = 600
	deedResultLimit  = 600
	deedRequestLimit = 400
)

// AddDeed records one call. Secrets are taken out first, as everywhere text
// from a tool is kept.
func (d *DB) AddDeed(deed Deed) (int64, error) {
	res, err := d.insertDeed(d.sql(), deed)
	if err != nil {
		return 0, err
	}

	id, err := res.LastInsertId()

	// Kept for half a year, tidied now and then rather than on every call.
	if err == nil && id%200 == 0 {
		d.PruneDeeds(time.Now().Add(-DeedsKept))
	}

	return id, err
}

// execer is the database, or a transaction on it.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// insertDeed writes one deed through the database or through a
// transaction, for a record that must be written together with what it
// records (see SwitchOutside).
func (d *DB) insertDeed(to execer, deed Deed) (sql.Result, error) {
	now := deed.CreatedAt
	if now.IsZero() {
		now = time.Now()
	}

	changes := 0
	if deed.Changes {
		changes = 1
	}

	res, err := to.Exec(`
		INSERT INTO deeds (conversation_id, task_id, tool, summary, summary_bg, asked, request, result,
			specialist, model, model_why, outcome, level, changes, leaves, millis, created_at, asked_by,
			decided_on, touched, invocation_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nullID(deed.ConversationID), nullID(deed.TaskID), deed.Tool,
		d.seal(redact.Text(truncate(deed.Summary, deedAskedLimit))),
		d.seal(redact.Text(truncate(deed.SummaryBG, deedAskedLimit))),
		d.seal(redact.Text(truncate(deed.Asked, deedAskedLimit))),
		d.seal(redact.Text(truncate(deed.Request, deedRequestLimit))),
		d.seal(redact.Text(truncate(deed.Result, deedResultLimit))),
		deed.Specialist, deed.Model, deed.ModelWhy, deed.Outcome, deed.Level, changes,
		d.seal(deed.Leaves), deed.Millis, now.UTC().Format(time.RFC3339Nano),
		d.seal(askedByName(redact.Text(truncate(deed.AskedBy, 120)))),
		decidedOn(deed.DecidedOn), d.seal(deed.Touched), deed.InvocationID,
	)
	if err != nil {
		return nil, fmt.Errorf("recording what was done: %w", err)
	}

	return res, nil
}

// decidedOn keeps only the one word the column holds.
func decidedOn(where string) string {
	if where == DecidedOnDevice {
		return where
	}

	return ""
}

// DeedsKept is how long the record of what was done is kept.
const DeedsKept = 183 * 24 * time.Hour

// PruneDeeds removes what was done before a moment.
func (d *DB) PruneDeeds(before time.Time) (int64, error) {
	res, err := d.sql().Exec(`DELETE FROM deeds WHERE created_at < ?`, before.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}

	return res.RowsAffected()
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}

	return id
}

/*
 * stillAsked leaves out a question that is written down again as decided.
 *
 * By its number where it has one. A brain from before 2.0.8 has none on its
 * deeds: there the question is the one of the same tool and conversation
 * asked within the five seconds before the deed was written, and the deed is
 * left out once such a question is decided, none like it still waits and a
 * later deed says how one ended. A
 * waiting deed with no question at all (a command that was started for
 * another program, say) is left as it is.
 */
const stillAsked = `NOT (d.outcome = 'waiting' AND CASE WHEN d.invocation_id > 0
	THEN EXISTS (SELECT 1 FROM deeds later WHERE later.invocation_id = d.invocation_id AND later.id > d.id)
	ELSE (SELECT COALESCE(MIN(i.status <> 'pending'), 0) FROM tool_invocations i
		WHERE i.tool = d.tool
		  AND (d.conversation_id IS NULL OR COALESCE(i.conversation_id, 0) = d.conversation_id)
		  AND (julianday(d.created_at) - julianday(i.created_at)) * 86400 BETWEEN -1 AND 5)
		AND EXISTS (SELECT 1 FROM deeds later WHERE later.conversation_id IS d.conversation_id
			AND later.id > d.id AND later.tool = d.tool AND later.outcome <> 'waiting')
	END)`

// DeedApproved is how a question reads that was said yes to and has no end
// written down yet: it is being carried out, or was cut short.
const DeedApproved = "approved"

// standsAs is how a deed ended, a question that is decided and not written
// down as decided by what became of it.
const standsAs = `CASE WHEN d.outcome = 'waiting' THEN CASE q.status
	WHEN 'approved' THEN 'approved' WHEN 'denied' THEN 'refused'
	WHEN 'done' THEN 'done' WHEN 'failed' THEN 'failed' ELSE d.outcome END
	ELSE d.outcome END`

// DeedFilter narrows the record to what somebody is looking for.
type DeedFilter struct {
	// Since is the oldest moment wanted; zero is everything.
	Since time.Time

	// Changes keeps only calls that change something.
	Changes bool

	// Leaves keeps only calls that sent something off this machine.
	Leaves bool

	// Conversation keeps one conversation's calls; zero is every one.
	Conversation int64

	// Outside keeps only what another program asked for.
	Outside bool

	// Tool keeps one tool's calls; empty is every tool.
	Tool string

	// Invocation keeps what is on record of one question.
	Invocation int64

	// Tools keeps the calls of these tools; empty is every tool.
	Tools []string

	// ID keeps one deed.
	ID int64

	// Limit is the most returned, newest first; zero is a hundred.
	Limit int
}

/*
 * Deeds is the record, newest first.
 *
 * A call made inside a task is shown with the task it belongs to, looked up
 * through the task's own conversation rather than stored twice, so a task
 * renamed later is named as it is now.
 *
 * A question is one line: waiting while it waits, and how it ended once it is
 * decided. See stillAsked and standsAs.
 */
func (d *DB) Deeds(f DeedFilter) ([]Deed, error) {
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}

	where := []string{"1 = 1"}
	args := []any{}

	if !f.Since.IsZero() {
		where = append(where, "d.created_at >= ?")
		args = append(args, f.Since.UTC().Format(time.RFC3339Nano))
	}

	if f.Changes {
		where = append(where, "d.changes = 1")
	}

	if f.Leaves {
		where = append(where, "d.leaves <> ''")
	}

	if f.Conversation != 0 {
		where = append(where, "d.conversation_id = ?")
		args = append(args, f.Conversation)
	}

	// The name is sealed, and a sealed name is never empty: empty is kept
	// as it is, so this can be asked of the database.
	if f.Outside {
		where = append(where, "d.asked_by <> ''")
	}

	if f.Tool != "" {
		where = append(where, "d.tool = ?")
		args = append(args, f.Tool)
	}

	if len(f.Tools) > 0 {
		where = append(where, "d.tool IN (?"+strings.Repeat(", ?", len(f.Tools)-1)+")")

		for _, t := range f.Tools {
			args = append(args, t)
		}
	}

	if f.Invocation != 0 {
		where = append(where, "d.invocation_id = ?")
		args = append(args, f.Invocation)
	}

	if f.ID != 0 {
		where = append(where, "d.id = ?")
		args = append(args, f.ID)
	}

	// One deed asked for by its number is that deed, whatever became of it.
	if f.ID == 0 {
		where = append(where, stillAsked)
	}

	args = append(args, limit)

	rows, err := d.sql().Query(`
		SELECT d.id, COALESCE(d.conversation_id, 0), COALESCE(t.id, d.task_id, 0), COALESCE(t.name, ''),
			d.tool, d.summary, d.summary_bg, d.asked, d.request, d.result, d.specialist, d.model, d.model_why,
			`+standsAs+`, d.level, d.changes, d.leaves, d.millis, d.created_at, d.asked_by,
			d.decided_on, d.touched, d.invocation_id
		FROM deeds d
		LEFT JOIN tool_invocations q ON q.id = d.invocation_id AND d.invocation_id > 0
		LEFT JOIN tasks t ON t.work_conversation_id = d.conversation_id AND d.conversation_id IS NOT NULL
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY d.id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("reading what was done: %w", err)
	}
	defer rows.Close()

	out := []Deed{}

	for rows.Next() {
		var deed Deed
		var changes int
		var created string

		if err := rows.Scan(&deed.ID, &deed.ConversationID, &deed.TaskID, &deed.TaskName,
			&deed.Tool, &deed.Summary, &deed.SummaryBG, &deed.Asked, &deed.Request, &deed.Result,
			&deed.Specialist, &deed.Model, &deed.ModelWhy, &deed.Outcome, &deed.Level,
			&changes, &deed.Leaves, &deed.Millis, &created, &deed.AskedBy,
			&deed.DecidedOn, &deed.Touched, &deed.InvocationID); err != nil {
			return nil, err
		}

		deed.Changes = changes == 1
		deed.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)

		out = append(out, deed)
	}

	return out, rows.Err()
}

// DeedOfInvocation is how a question ended, when it is on record.
func (d *DB) DeedOfInvocation(id int64) (Deed, bool, error) {
	list, err := d.Deeds(DeedFilter{Invocation: id, Limit: 1})
	if err != nil || len(list) == 0 {
		return Deed{}, false, err
	}

	return list[0], true, nil
}

/*
 * ForgetDeedsOf takes a deleted conversation's words out of the record.
 *
 * The calls stay — what was done on this machine is not undone by tidying a
 * transcript away, and the record of it is what makes the assistant
 * accountable — but what was asked, what the call was handed and what came
 * back go with the conversation they were said in.
 */
func (d *DB) ForgetDeedsOf(conversationID int64) error {
	_, err := d.sql().Exec(`
		UPDATE deeds SET request = '', asked = '', result = '', conversation_id = NULL
		WHERE conversation_id = ?`, conversationID)

	return err
}

// SetSources keeps an answer's numbered sources with the message.
func (d *DB) SetSources(messageID int64, sources any) error {
	raw, err := json.Marshal(sources)
	if err != nil {
		return err
	}

	_, err = d.sql().Exec(`
		INSERT INTO message_sources (message_id, sources) VALUES (?, ?)
		ON CONFLICT(message_id) DO UPDATE SET sources = excluded.sources`,
		messageID, d.seal(string(raw)))

	return err
}

// Sources is a message's numbered sources, or nil when it has none.
func (d *DB) Sources(messageID int64) (json.RawMessage, error) {
	var raw string

	err := d.sql().QueryRow(`SELECT sources FROM message_sources WHERE message_id = ?`, messageID).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	return json.RawMessage(raw), nil
}

/*
 * FinishDeed writes how something that was recorded as started ended: its
 * outcome, what it came to and how long it took. For the one kind of deed
 * that is written before it happens because it cannot be taken back (a
 * command run for another program); everything else is recorded once, when
 * it is over.
 */
func (d *DB) FinishDeed(id int64, outcome, result string, millis int64) error {
	res, err := d.sql().Exec(`UPDATE deeds SET outcome = ?, result = ?, millis = ? WHERE id = ?`,
		outcome, d.seal(redact.Text(truncate(result, deedResultLimit))), millis, id)
	if err != nil {
		return fmt.Errorf("recording how it ended: %w", err)
	}

	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("there is no record %d to finish", id)
	}

	return nil
}
