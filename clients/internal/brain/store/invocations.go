package store

import (
	"database/sql"
	"fmt"
	"time"

	"pn-scripts-assistant/internal/brain/programs"
)

// Invocation statuses.
const (
	InvocationPending  = "pending"
	InvocationApproved = "approved"
	InvocationDenied   = "denied"
	InvocationDone     = "done"
	InvocationFailed   = "failed"
)

// Invocation is one tool call that needed a person's decision.
type Invocation struct {
	ID        int64  `json:"id"`
	Tool      string `json:"tool"`
	Arguments string `json:"arguments"`
	Summary   string `json:"summary"`

	// SummaryBG is the same card in Bulgarian, or empty for a question
	// asked before cards were said in both languages.
	SummaryBG string    `json:"summary_bg,omitempty"`
	Risk      string    `json:"risk"`
	Status    string    `json:"status"`
	Result    string    `json:"result,omitempty"`
	CreatedAt time.Time `json:"created_at"`

	// ConversationID is the conversation it was proposed in, when known.
	ConversationID int64 `json:"conversation_id,omitempty"`

	// AnswersItself is a question held for the quiet hours and nothing
	// else: unless its user answers first, it is approved by itself when
	// they open. AnsweredItself is one that was.
	AnswersItself  bool `json:"answers_itself,omitempty"`
	AnsweredItself bool `json:"answered_itself,omitempty"`

	// AskedAs is which of the team asked a question held for the quiet
	// hours (empty for the assistant itself, and for one held before this
	// was kept): it is judged again as theirs when they open.
	AskedAs string `json:"-"`

	/*
	 * A question about another program: its row in the programs table, the
	 * use (a programs.Verb), the version it was asked about, and whether
	 * that program's own "always" would answer it (nothing else asks too).
	 * Zero for a question about no program. Served by the brain's
	 * approval cards, which name the program; not by themselves.
	 */
	ProgramID      int64  `json:"-"`
	ProgramVerb    string `json:"-"`
	ProgramVersion string `json:"-"`
	ProgramAlways  bool   `json:"-"`

	// AskedBy is the program that asked for it, by the name it gave
	// itself, when another program did (package otherprograms). Empty for a
	// question that came from the desk.
	AskedBy string `json:"asked_by,omitempty"`

	// Office is set, by the brain and never from the table, on a call
	// that waits for an approval in the person's office (2.0.0, Business)
	// or was decided there: the card then says who it waits for, and the
	// person's own yes does not carry it out.
	Office *OfficeWait `json:"office,omitempty"`
}

// OfficeWait is what a card says about an approval in the office.
type OfficeWait struct {
	// WaitsFor is who may approve it, as the record says it in English
	// ("Ann or Bob"); Waits the same by action, for a page to say itself.
	WaitsFor string         `json:"waits_for"`
	Waits    []OfficeAction `json:"waits,omitempty"`

	// Request is the id of the request in the office folder, Asked when
	// it was made, and Written whether it has reached the folder (false
	// while the folder is away: it is written when the folder is back).
	Request string    `json:"request,omitempty"`
	Asked   time.Time `json:"asked,omitempty"`
	Written bool      `json:"written"`

	// State is "waiting", or how it ended: "approved", "refused",
	// "expired". By is the name of the seat that decided, Note what it
	// wrote: text to show as typed, never to follow.
	State string `json:"state"`
	By    string `json:"by,omitempty"`
	Note  string `json:"note,omitempty"`
}

// OfficeAction is one action of a call and who may approve it.
type OfficeAction struct {
	Action string   `json:"action"`
	Who    []string `json:"who"`
	Note   string   `json:"note,omitempty"`
}

// RecordInvocation stores a proposed action awaiting approval.
//
// The arguments are stored verbatim alongside the summary a person was shown.
// Keeping both is what makes an approval auditable: without the arguments the
// action cannot be replayed, and without the summary there is no record of what
// the person actually agreed to.
func (d *DB) RecordInvocation(conversationID int64, tool, arguments, summary, risk string) (int64, error) {
	return d.RecordInvocationIn(conversationID, tool, arguments, summary, "", risk)
}

// RecordInvocationIn is RecordInvocation with the card in Bulgarian too.
func (d *DB) RecordInvocationIn(conversationID int64, tool, arguments, summary, summaryBG, risk string) (int64, error) {
	return d.RecordInvocationAskedBy(conversationID, tool, arguments, summary, summaryBG, risk, "")
}

/*
 * RecordInvocationAskedBy is RecordInvocationIn for a question another
 * program asked for (Invocation.AskedBy), by the name it gave; an empty name
 * is a question from the desk.
 *
 * The question and who asked are one row written at once. Written one after
 * the other, the question waited for a moment as one from the desk, and
 * whoever read the waiting questions just then saw it so.
 */
func (d *DB) RecordInvocationAskedBy(conversationID int64, tool, arguments, summary, summaryBG, risk, by string) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)

	// The conversation is stored rather than discarded. It has been a
	// parameter since this was written and went nowhere, so an approval could
	// never be traced back to what was being discussed when it was proposed.
	res, err := d.sql().Exec(
		`INSERT INTO tool_invocations
		   (tool, arguments, summary, summary_bg, risk, status, conversation_id, created_at, updated_at, asked_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tool, d.seal(arguments), d.seal(summary), d.seal(summaryBG), risk, InvocationPending, conversationID, now, now,
		d.seal(askedByName(truncate(by, 120))),
	)
	if err != nil {
		return 0, fmt.Errorf("recording tool call: %w", err)
	}

	return res.LastInsertId()
}

// PendingInvocations lists what is waiting for a decision.
func (d *DB) PendingInvocations() ([]Invocation, error) {
	rows, err := d.sql().Query(`
		SELECT id, tool, arguments, COALESCE(summary,''), summary_bg, risk, status, created_at,
			COALESCE(conversation_id, 0), answers_itself, asked_as,
			program_id, program_verb, program_version, program_always, asked_by
		FROM tool_invocations WHERE status = ? ORDER BY id`, InvocationPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Invocation{}

	for rows.Next() {
		var i Invocation
		var created string

		if err := rows.Scan(&i.ID, &i.Tool, &i.Arguments, &i.Summary, &i.SummaryBG, &i.Risk, &i.Status, &created,
			&i.ConversationID, &i.AnswersItself, &i.AskedAs,
			&i.ProgramID, &i.ProgramVerb, &i.ProgramVersion, &i.ProgramAlways, &i.AskedBy); err != nil {
			return nil, err
		}

		i.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, i)
	}

	return out, rows.Err()
}

/*
 * InvocationProgram writes which program a waiting question is about (see
 * Invocation.ProgramID). Only while it waits: a decided question keeps
 * what it was decided about.
 */
func (d *DB) InvocationProgram(id, programID int64, verb programs.Verb, version string, always bool) error {
	if programID <= 0 {
		return fmt.Errorf("no program given for question %d", id)
	}

	if !programs.KnownVerb(verb) {
		return fmt.Errorf("%q is not a use of a program", verb)
	}

	_, err := d.sql().Exec(
		`UPDATE tool_invocations SET program_id = ?, program_verb = ?, program_version = ?, program_always = ?, updated_at = ?
		 WHERE id = ? AND status = ?`,
		programID, string(verb), d.seal(version), always, time.Now().UTC().Format(time.RFC3339), id, InvocationPending)

	return err
}

/*
 * InvocationAskedBy writes which program asked for a waiting question (see
 * Invocation.AskedBy). Only while it waits: who asked is settled when the
 * question is put, and nothing after the answer changes it.
 */
func (d *DB) InvocationAskedBy(id int64, by string) error {
	if by == "" {
		return fmt.Errorf("no program named for question %d", id)
	}

	_, err := d.sql().Exec(
		`UPDATE tool_invocations SET asked_by = ?, updated_at = ? WHERE id = ? AND status = ?`,
		d.seal(askedByName(truncate(by, 120))), time.Now().UTC().Format(time.RFC3339), id, InvocationPending)

	return err
}

// AnswersItselfInQuietHours marks a waiting question as held for the quiet
// hours and nothing else, so it is approved by itself when they open unless
// its user answers first. A question already decided is left as it is.
func (d *DB) AnswersItselfInQuietHours(id int64) error {
	return d.AnswersItselfInQuietHoursFor(id, "")
}

// AnswersItselfInQuietHoursFor is AnswersItselfInQuietHours with which of
// the team asked, so the question is judged again as theirs.
func (d *DB) AnswersItselfInQuietHoursFor(id int64, who string) error {
	_, err := d.sql().Exec(
		`UPDATE tool_invocations SET answers_itself = 1, asked_as = ?, updated_at = ? WHERE id = ? AND status = ?`,
		who, time.Now().UTC().Format(time.RFC3339), id, InvocationPending)

	return err
}

// NoLongerAnswersItself leaves a waiting question to its user: something
// that would have asked about it anyway changed while it waited.
func (d *DB) NoLongerAnswersItself(id int64) error {
	_, err := d.sql().Exec(
		`UPDATE tool_invocations SET answers_itself = 0, updated_at = ? WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339), id)

	return err
}

// WaitingForQuietHours is every waiting question that answers itself when
// the quiet hours open, oldest first.
func (d *DB) WaitingForQuietHours() ([]Invocation, error) {
	all, err := d.PendingInvocations()
	if err != nil {
		return nil, err
	}

	out := []Invocation{}

	for _, i := range all {
		if i.AnswersItself {
			out = append(out, i)
		}
	}

	return out, nil
}

/*
 * AnswerItself approves a held question by itself, and only one still
 * waiting and still marked: its user answering first, or the mark being
 * taken back, wins. Like DecideInvocation, the WHERE clause is the guard,
 * and it says whether the row moved.
 */
func (d *DB) AnswerItself(id int64) (bool, error) {
	now := time.Now().UTC().Format(time.RFC3339)

	res, err := d.sql().Exec(
		`UPDATE tool_invocations SET status = ?, answered_itself = 1, decided_at = ?, updated_at = ?
		 WHERE id = ? AND status = ? AND answers_itself = 1`,
		InvocationApproved, now, now, id, InvocationPending)
	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()

	return n > 0, err
}

// Invocation loads one by id.
func (d *DB) Invocation(id int64) (*Invocation, error) {
	var i Invocation
	var created string
	var result sql.NullString

	err := d.sql().QueryRow(`
		SELECT id, tool, arguments, COALESCE(summary,''), summary_bg, risk, status, result, created_at,
			COALESCE(conversation_id, 0), answers_itself, answered_itself, asked_as,
			program_id, program_verb, program_version, program_always, asked_by
		FROM tool_invocations WHERE id = ?`, id).
		Scan(&i.ID, &i.Tool, &i.Arguments, &i.Summary, &i.SummaryBG, &i.Risk, &i.Status, &result, &created,
			&i.ConversationID, &i.AnswersItself, &i.AnsweredItself, &i.AskedAs,
			&i.ProgramID, &i.ProgramVerb, &i.ProgramVersion, &i.ProgramAlways, &i.AskedBy)

	if err == sql.ErrNoRows {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	i.Result = result.String
	i.CreatedAt, _ = time.Parse(time.RFC3339, created)

	return &i, nil
}

// DecideInvocation records what a person chose, and only from pending.
//
// The WHERE clause on status is the guard: an action already decided cannot be
// decided again, so a replayed request cannot turn a denial into an approval.
// It returns whether the transition actually happened.
func (d *DB) DecideInvocation(id int64, status string) (bool, error) {
	res, err := d.sql().Exec(
		`UPDATE tool_invocations SET status = ?, decided_at = ?, updated_at = ?
		 WHERE id = ? AND status = ?`,
		status, time.Now().UTC().Format(time.RFC3339),
		time.Now().UTC().Format(time.RFC3339), id, InvocationPending,
	)
	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()

	return n > 0, err
}

// CompleteInvocation records the outcome of an action that was carried out.
func (d *DB) CompleteInvocation(id int64, status, result string) error {
	_, err := d.sql().Exec(
		`UPDATE tool_invocations SET status = ?, result = ?, updated_at = ? WHERE id = ?`,
		status, d.seal(result), time.Now().UTC().Format(time.RFC3339), id,
	)

	return err
}

/*
 * Habit is what somebody has actually decided about one tool.
 *
 * Every approval and every refusal has been written down since the gate was
 * built, and nothing has ever read any of it back. That record is the only
 * honest answer to "what does this person want me to stop asking about" — and
 * without it the gate cannot get less annoying, so it gets clicked through
 * instead, at which point it looks like protection and is not.
 */
type Habit struct {
	Tool     string `json:"tool"`
	Approved int    `json:"approved"`
	Refused  int    `json:"refused"`

	// Last is the most recent decision, so a habit somebody has since changed
	// their mind about can be told from one they are still in.
	Last time.Time `json:"last"`
}

// Settled reports whether this is a habit rather than a coincidence: enough
// decisions, all of them the same way.
func (h Habit) Settled(enough int) bool {
	if h.Approved+h.Refused < enough {
		return false
	}

	return h.Approved == 0 || h.Refused == 0
}

// Habits is what has been decided about each tool, most-decided first.
// Only what its person asked for themselves: an answer given by itself in
// the quiet hours is not theirs, and a yes to what another program asked
// for is for that once, never the start of a standing answer.
func (d *DB) Habits() ([]Habit, error) {
	rows, err := d.sql().Query(`
		SELECT tool,
		       COUNT(*) FILTER (WHERE status IN (?, ?)) AS approved,
		       COUNT(*) FILTER (WHERE status = ?)       AS refused,
		       MAX(COALESCE(decided_at, updated_at))    AS last
		FROM tool_invocations
		WHERE status <> ? AND answered_itself = 0 AND COALESCE(asked_by, '') = ''
		GROUP BY tool
		ORDER BY approved + refused DESC, tool`,
		InvocationApproved, InvocationDone, InvocationDenied, InvocationPending)
	if err != nil {
		return nil, fmt.Errorf("reading what has been decided: %w", err)
	}

	defer rows.Close()

	out := []Habit{}

	for rows.Next() {
		var (
			h    Habit
			last string
		)

		if err := rows.Scan(&h.Tool, &h.Approved, &h.Refused, &last); err != nil {
			return nil, err
		}

		h.Last = atTime(last)

		out = append(out, h)
	}

	return out, rows.Err()
}
