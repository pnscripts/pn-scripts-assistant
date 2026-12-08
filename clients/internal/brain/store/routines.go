package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"pn-scripts-assistant/internal/brain/routines"
)

/*
 * Automatic tasks (package routines; brain/routines.go runs them).
 *
 * The name and the words of a routine are sealed, like everything else its
 * person wrote; a run's result is sealed too, because it says what was in
 * the mail or the documents. Times are kept in UTC, RFC 3339 with
 * nanoseconds, and compared as times in Go.
 */

// What a run is doing or how it ended.
const (
	RoutineRunning = "running" // under way (a task: see its own state)
	RoutineDone    = "done"
	RoutineWaiting = "waiting" // its task waits for a decision
	RoutineFailed  = "failed"
	RoutineSkipped = "skipped" // not run, and said why (the one before still busy)
	RoutineStopped = "stopped" // stopped: out of time, closed, or by its person
)

// RoutineRun is one time a routine came round.
type RoutineRun struct {
	ID        int64     `json:"id"`
	RoutineID int64     `json:"routine_id"`
	Title     string    `json:"title"`
	Kind      string    `json:"kind"`
	Due       time.Time `json:"due"`
	Started   time.Time `json:"started"`
	Ended     time.Time `json:"ended,omitempty"`
	State     string    `json:"state"`

	// Late is why it started late (routines.Late*), or "" on time.
	Late string `json:"late,omitempty"`

	Result   string `json:"result,omitempty"`
	ResultBG string `json:"result_bg,omitempty"`
	TaskID   int64  `json:"task_id,omitempty"`
}

// ErrNoRoutine is a routine that is not there.
var ErrNoRoutine = errors.New("there is no such automatic task")

// ErrTooManyRoutines is one more than routines.MostRoutines.
var ErrTooManyRoutines = errors.New("there are already 20 automatic tasks: remove one first")

const stamp = time.RFC3339Nano

func timeText(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return t.UTC().Format(stamp)
}

func textTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}

	t, _ := time.Parse(stamp, s)

	return t
}

/*
 * AddRoutine keeps a routine that routines.Check passed. The limit is
 * counted in the same statement that writes the row, so two presses at
 * once cannot make the twenty-first.
 */
func (d *DB) AddRoutine(r routines.Routine) (routines.Routine, error) {
	schedule, err := json.Marshal(r.Schedule)
	if err != nil {
		return routines.Routine{}, err
	}

	if r.Made.IsZero() {
		r.Made = time.Now()
	}

	res, err := d.sql().Exec(`INSERT INTO routines (kind, template, title, instruction, schedule, enabled, made_at)
		SELECT ?, ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM routines) < ?`,
		string(r.Kind), r.Template, d.seal(r.Title), d.seal(r.Instruction), string(schedule), r.On,
		timeText(r.Made), routines.MostRoutines)
	if err != nil {
		return routines.Routine{}, fmt.Errorf("keeping the automatic task: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return routines.Routine{}, ErrTooManyRoutines
	}

	r.ID, _ = res.LastInsertId()

	return r, nil
}

const routineColumns = `id, kind, template, title, instruction, schedule, enabled, made_at, handled`

func scanRoutine(row interface{ Scan(...any) error }) (routines.Routine, error) {
	var (
		r                       routines.Routine
		kind, schedule          string
		made, handled           string
		title, instruction, tpl string
	)

	if err := row.Scan(&r.ID, &kind, &tpl, &title, &instruction, &schedule, &r.On, &made, &handled); err != nil {
		return routines.Routine{}, err
	}

	r.Kind, r.Template, r.Title, r.Instruction = routines.Kind(kind), tpl, title, instruction
	r.Made, r.Handled = textTime(made), textTime(handled)

	if err := json.Unmarshal([]byte(schedule), &r.Schedule); err != nil {
		return routines.Routine{}, fmt.Errorf("the schedule of automatic task %d cannot be read: %w", r.ID, err)
	}

	return r, nil
}

// Routines is every routine, in the order they were made.
func (d *DB) Routines() ([]routines.Routine, error) {
	rows, err := d.sql().Query(`SELECT ` + routineColumns + ` FROM routines ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []routines.Routine{}

	for rows.Next() {
		r, err := scanRoutine(rows)
		if err != nil {
			return nil, err
		}

		out = append(out, r)
	}

	return out, rows.Err()
}

// Routine is one routine, or ErrNoRoutine.
func (d *DB) Routine(id int64) (routines.Routine, error) {
	r, err := scanRoutine(d.sql().QueryRow(`SELECT `+routineColumns+` FROM routines WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return routines.Routine{}, ErrNoRoutine
	}

	return r, err
}

/*
 * ChangeRoutine writes a routine's name, words, schedule and switch (its
 * kind stays what it was made as). A changed schedule starts counting from
 * now: handled is set to the moment of the change, so moving a daily run
 * from 09:00 to 07:00 at eight does not run it at once for 07:00. So does
 * a routine switched on here, as SetRoutineOn: what it missed while off is
 * not caught up.
 */
func (d *DB) ChangeRoutine(r routines.Routine, now time.Time) error {
	schedule, err := json.Marshal(r.Schedule)
	if err != nil {
		return err
	}

	res, err := d.sql().Exec(`UPDATE routines SET title = ?, instruction = ?, schedule = ?, enabled = ?,
		handled = CASE WHEN schedule = ? AND NOT (enabled = 0 AND ?) THEN handled ELSE ? END WHERE id = ?`,
		d.seal(r.Title), d.seal(r.Instruction), string(schedule), r.On, string(schedule), r.On, timeText(now), r.ID)
	if err != nil {
		return err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoRoutine
	}

	return nil
}

/*
 * SetRoutineOn switches a routine on or off. Switched on, it counts from
 * now: the runs it missed while it was off are not caught up, because its
 * person did not want them then.
 */
func (d *DB) SetRoutineOn(id int64, on bool, now time.Time) error {
	res, err := d.sql().Exec(`UPDATE routines SET enabled = ?,
		handled = CASE WHEN ? AND enabled = 0 THEN ? ELSE handled END WHERE id = ?`,
		on, on, timeText(now), id)
	if err != nil {
		return err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoRoutine
	}

	return nil
}

// DeleteRoutine removes a routine and the record of its runs.
func (d *DB) DeleteRoutine(id int64) error {
	tx, err := d.sql().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.Exec(`DELETE FROM routines WHERE id = ?`, id)
	if err != nil {
		return err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoRoutine
	}

	if _, err := tx.Exec(`DELETE FROM routine_runs WHERE routine_id = ?`, id); err != nil {
		return err
	}

	return tx.Commit()
}

/*
 * ClaimRoutineRun writes the run of routine id due at due and marks that
 * run handled, in one transaction, but only when it is not handled yet and
 * the routine is still on. ok is false when somebody else took it, it was
 * handled, or the routine went away or off meanwhile: then nothing runs.
 */
func (d *DB) ClaimRoutineRun(id int64, due, started time.Time, state, late, result, resultBG string) (int64, bool, error) {
	tx, err := d.sql().Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()

	var handled string
	var on bool

	err = tx.QueryRow(`SELECT handled, enabled FROM routines WHERE id = ?`, id).Scan(&handled, &on)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}

	if err != nil {
		return 0, false, err
	}

	if !on || (!textTime(handled).IsZero() && !due.After(textTime(handled))) {
		return 0, false, nil
	}

	ended := ""
	if state != RoutineRunning {
		ended = timeText(started)
	}

	res, err := tx.Exec(`INSERT OR IGNORE INTO routine_runs (routine_id, due_at, started_at, ended_at, state, late, result, result_bg)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, timeText(due), timeText(started), ended, state, late, d.seal(result), d.seal(resultBG))
	if err != nil {
		return 0, false, err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return 0, false, nil
	}

	runID, _ := res.LastInsertId()

	if _, err := tx.Exec(`UPDATE routines SET handled = ? WHERE id = ?`, timeText(due), id); err != nil {
		return 0, false, err
	}

	// The oldest runs of this routine beyond what is kept.
	if _, err := tx.Exec(`DELETE FROM routine_runs WHERE routine_id = ? AND id NOT IN
		(SELECT id FROM routine_runs WHERE routine_id = ? ORDER BY id DESC LIMIT ?)`,
		id, id, routines.MostRunsKept); err != nil {
		return 0, false, err
	}

	if err := tx.Commit(); err != nil {
		return 0, false, err
	}

	return runID, true, nil
}

// SetRoutineRunTask ties a run to the task doing its work.
func (d *DB) SetRoutineRunTask(runID, taskID int64) error {
	_, err := d.sql().Exec(`UPDATE routine_runs SET task_id = ? WHERE id = ?`, taskID, runID)

	return err
}

// SetRoutineRunState writes how a run stands; a run that ended gets its end.
// A run already ended is not written over.
func (d *DB) SetRoutineRunState(runID int64, state, result, resultBG string, at time.Time) error {
	ended := ""
	if state != RoutineRunning && state != RoutineWaiting {
		ended = timeText(at)
	}

	_, err := d.sql().Exec(`UPDATE routine_runs SET state = ?, result = ?, result_bg = ?, ended_at = ?
		WHERE id = ? AND ended_at = ''`,
		state, d.seal(result), d.seal(resultBG), ended, runID)

	return err
}

const runColumns = `r.id, r.routine_id, COALESCE(t.title, ''), COALESCE(t.kind, ''), r.due_at, r.started_at,
	r.ended_at, r.state, r.late, r.result, r.result_bg, r.task_id`

func scanRun(row interface{ Scan(...any) error }) (RoutineRun, error) {
	var (
		r                     RoutineRun
		due, started, endedAt string
	)

	if err := row.Scan(&r.ID, &r.RoutineID, &r.Title, &r.Kind, &due, &started, &endedAt, &r.State, &r.Late,
		&r.Result, &r.ResultBG, &r.TaskID); err != nil {
		return RoutineRun{}, err
	}

	r.Due, r.Started, r.Ended = textTime(due), textTime(started), textTime(endedAt)

	return r, nil
}

// RoutineRuns is the newest runs of every routine, newest first.
func (d *DB) RoutineRuns(most int) ([]RoutineRun, error) {
	rows, err := d.sql().Query(`SELECT `+runColumns+` FROM routine_runs r
		LEFT JOIN routines t ON t.id = r.routine_id ORDER BY r.started_at DESC, r.id DESC LIMIT ?`, most)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []RoutineRun{}

	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}

		out = append(out, r)
	}

	return out, rows.Err()
}

// UnfinishedRoutineRuns is every run still running or waiting, oldest first.
func (d *DB) UnfinishedRoutineRuns() ([]RoutineRun, error) {
	rows, err := d.sql().Query(`SELECT ` + runColumns + ` FROM routine_runs r
		LEFT JOIN routines t ON t.id = r.routine_id WHERE r.ended_at = '' ORDER BY r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []RoutineRun{}

	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}

		out = append(out, r)
	}

	return out, rows.Err()
}

// PendingInvocationsOfTask is the cards a task waits on.
func (d *DB) PendingInvocationsOfTask(taskID int64) ([]Invocation, error) {
	all, err := d.PendingInvocations()
	if err != nil {
		return nil, err
	}

	rows, err := d.sql().Query(`SELECT id FROM tool_invocations WHERE task_id = ? AND status = ?`, taskID, InvocationPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	mine := map[int64]bool{}

	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}

		mine[id] = true
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := []Invocation{}

	for _, i := range all {
		if mine[i.ID] {
			out = append(out, i)
		}
	}

	return out, nil
}
