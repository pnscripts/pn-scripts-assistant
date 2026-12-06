package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNoReminder is a reminder that is not there (any more).
var ErrNoReminder = errors.New("there is no such reminder")

// Reminder is something the brain has to say at a particular time.
type Reminder struct {
	ID        int64      `json:"id"`
	What      string     `json:"what"`
	At        time.Time  `json:"at"`
	SaidAt    *time.Time `json:"said_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`

	// AskedBy is the program that set it, as it named itself; empty for
	// the assistant's own and its person's. Who set a reminder is told by
	// this, never by its words.
	AskedBy string `json:"-"`
}

// AddReminder records something to say later.
func (d *DB) AddReminder(what string, at time.Time) (Reminder, error) {
	return d.AddReminderFor("", what, at)
}

/*
 * AddReminderFor records something to say later that a program asked for,
 * with the name it gave, in the same statement: a reminder is never there
 * without who set it.
 */
func (d *DB) AddReminderFor(by, what string, at time.Time) (Reminder, error) {
	now := time.Now().UTC()

	// The name is sealed, and a sealed name is never empty: empty is kept
	// as it is, so who set it can be asked of the database.
	res, err := d.sql().Exec(
		`INSERT INTO reminders (what, at, created_at, asked_by) VALUES (?, ?, ?, ?)`,
		d.seal(what), at.UTC().Format(time.RFC3339), now.Format(time.RFC3339), d.seal(by))
	if err != nil {
		return Reminder{}, fmt.Errorf("saving the reminder: %w", err)
	}

	id, _ := res.LastInsertId()

	return Reminder{ID: id, What: what, At: at, CreatedAt: now, AskedBy: by}, nil
}

// RemindersOfPrograms is the reminders other programs set that were not
// said yet, soonest first.
func (d *DB) RemindersOfPrograms() ([]Reminder, error) {
	rows, err := d.sql().Query(`SELECT id, what, at, said_at, created_at, asked_by FROM reminders
		WHERE said_at IS NULL AND asked_by <> '' ORDER BY at`)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	return scanReminders(rows)
}

/*
 * NameRemindersOnce writes who set each reminder not said yet that names
 * nobody, as name decides (empty leaves it), once per brain, in one
 * transaction with the chore's name. Decided in Go: the words are sealed
 * and differ in every copy.
 */
func (d *DB) NameRemindersOnce(chore string, name func(Reminder) string) (int, error) {
	tx, err := d.sql().Begin()
	if err != nil {
		return 0, err
	}

	defer tx.Rollback()

	var done int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM chores WHERE name = ?`, chore).Scan(&done); err != nil {
		return 0, fmt.Errorf("asking whether %s was done: %w", chore, err)
	}

	if done > 0 {
		return 0, nil
	}

	rows, err := tx.Query(`SELECT id, what, at, said_at, created_at, asked_by FROM reminders
		WHERE said_at IS NULL AND asked_by = '' ORDER BY id`)
	if err != nil {
		return 0, err
	}

	found, err := scanReminders(rows)
	rows.Close()

	if err != nil {
		return 0, err
	}

	named := 0

	for _, r := range found {
		by := name(r)
		if by == "" {
			continue
		}

		if _, err := tx.Exec(`UPDATE reminders SET asked_by = ? WHERE id = ?`, d.seal(by), r.ID); err != nil {
			return 0, fmt.Errorf("naming who set reminder %d: %w", r.ID, err)
		}

		named++
	}

	now := time.Now().UTC().Format(time.RFC3339)

	if _, err := tx.Exec(`INSERT INTO chores (name, done_at) VALUES (?, ?)`, chore, now); err != nil {
		return 0, fmt.Errorf("recording %s: %w", chore, err)
	}

	return named, tx.Commit()
}

// Reminders lists what is still to come, soonest first.
func (d *DB) Reminders(includeSaid bool, limit int) ([]Reminder, error) {
	query := `SELECT id, what, at, said_at, created_at, asked_by FROM reminders`
	if !includeSaid {
		query += ` WHERE said_at IS NULL`
	}

	query += ` ORDER BY at LIMIT ?`

	rows, err := d.sql().Query(query, limit)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	return scanReminders(rows)
}

/*
 * DueReminders returns what should be said by now and has not been.
 *
 * The read and the marking are separate on purpose: something is only marked as
 * said once it has actually been said, so a brain that is stopped between the
 * two still owes the reminder rather than having silently swallowed it.
 */
func (d *DB) DueReminders(now time.Time) ([]Reminder, error) {
	rows, err := d.sql().Query(
		`SELECT id, what, at, said_at, created_at, asked_by FROM reminders
		 WHERE said_at IS NULL AND at <= ? ORDER BY at`,
		now.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	return scanReminders(rows)
}

/*
 * MarkReminderSaid records that somebody has been told: the reminder as it
 * was read when due (its time), and only while it is still owed at that
 * time. Moved by Snooze while it was being said, it stays owed at its new
 * time; marked done meanwhile, it keeps the moment of the press.
 */
func (d *DB) MarkReminderSaid(id int64, at, when time.Time) error {
	_, err := d.sql().Exec(`UPDATE reminders SET said_at = ? WHERE id = ? AND at = ? AND said_at IS NULL`,
		when.UTC().Format(time.RFC3339), id, at.UTC().Format(time.RFC3339))

	return err
}

/*
 * RemindersForDay is what the Day screen shows, soonest first: every
 * reminder still owed before until, and the ones of the day that begins at
 * day (until the next day) said or marked done since it began. Only these:
 * a history of said reminders never pushes today's out of a limit.
 */
func (d *DB) RemindersForDay(day, next, until time.Time) ([]Reminder, error) {
	f := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }

	rows, err := d.sql().Query(`SELECT id, what, at, said_at, created_at, asked_by FROM reminders
		WHERE (said_at IS NULL AND at < ?) OR (said_at IS NOT NULL AND at >= ? AND at < ? AND said_at >= ?)
		ORDER BY at`, f(until), f(day), f(next), f(day))
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	return scanReminders(rows)
}

// Reminder is one reminder, said or not.
func (d *DB) Reminder(id int64) (Reminder, error) {
	rows, err := d.sql().Query(`SELECT id, what, at, said_at, created_at, asked_by FROM reminders WHERE id = ?`, id)
	if err != nil {
		return Reminder{}, err
	}

	defer rows.Close()

	found, err := scanReminders(rows)
	if err != nil {
		return Reminder{}, err
	}

	if len(found) == 0 {
		return Reminder{}, ErrNoReminder
	}

	return found[0], nil
}

/*
 * ReminderDone is its person saying "done" (the Day screen): it is not
 * said any more. Kept as said at the moment of the press, so the screen
 * can tell one done before its time from one that was said; pressed again
 * it keeps the first moment.
 */
func (d *DB) ReminderDone(id int64, when time.Time) (Reminder, error) {
	if _, err := d.sql().Exec(`UPDATE reminders SET said_at = ? WHERE id = ? AND said_at IS NULL`,
		when.UTC().Format(time.RFC3339), id); err != nil {
		return Reminder{}, err
	}

	return d.Reminder(id)
}

/*
 * SnoozeReminder moves a reminder to a new time and makes it owed again,
 * whether it was said, done or still waiting (the Day screen's Snooze).
 * One statement: the watcher marks a reminder said only at the time it
 * read (MarkReminderSaid), so a snooze pressed while it was being said
 * is kept.
 */
func (d *DB) SnoozeReminder(id int64, until time.Time) (Reminder, error) {
	res, err := d.sql().Exec(`UPDATE reminders SET at = ?, said_at = NULL WHERE id = ?`,
		until.UTC().Format(time.RFC3339), id)
	if err != nil {
		return Reminder{}, err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return Reminder{}, ErrNoReminder
	}

	return d.Reminder(id)
}

// ForgetReminder removes one.
func (d *DB) ForgetReminder(id int64) error {
	res, err := d.sql().Exec(`DELETE FROM reminders WHERE id = ?`, id)
	if err != nil {
		return err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("there is no reminder %d", id)
	}

	return nil
}

func scanReminders(rows *sql.Rows) ([]Reminder, error) {
	var out []Reminder

	for rows.Next() {
		var (
			r          Reminder
			at, create string
			said       sql.NullString
		)

		if err := rows.Scan(&r.ID, &r.What, &at, &said, &create, &r.AskedBy); err != nil {
			return nil, err
		}

		r.At, _ = time.Parse(time.RFC3339, at)
		r.CreatedAt, _ = time.Parse(time.RFC3339, create)

		if said.Valid {
			if t, err := time.Parse(time.RFC3339, said.String); err == nil {
				r.SaidAt = &t
			}
		}

		out = append(out, r)
	}

	return out, rows.Err()
}
