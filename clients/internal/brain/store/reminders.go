package store

import (
	"database/sql"
	"fmt"
	"time"
)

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

// MarkReminderSaid records that somebody has been told.
func (d *DB) MarkReminderSaid(id int64, when time.Time) error {
	_, err := d.sql().Exec(`UPDATE reminders SET said_at = ? WHERE id = ?`,
		when.UTC().Format(time.RFC3339), id)

	return err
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
