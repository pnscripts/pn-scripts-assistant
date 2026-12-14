package store

import (
	"fmt"
	"regexp"
	"time"
)

/*
 * How often each built-in tool is called, counted on this computer only.
 *
 * 1.5.0 switched groups of tools off and merged others on the strength of
 * code size, risk and duplication, because there was nothing else to go on:
 * nobody, the people who wrote it included, knew what was actually used.
 * 2.0.0 removes things, and removing on a guess is how something a person
 * relied on disappears. So the program counts, and shows its owner the
 * count on the Upkeep page.
 *
 * What is kept is a name from the program's own list of tools, the merged
 * tool it was reached through, a day and a number. Not the arguments, not
 * the result, not which conversation, not the hour. The caller hands in only
 * names it knows to be built in (see agent.Loop.count): a skill somebody
 * taught it or an integration's tool has a name its owner chose, and that
 * can say something about them, so those are counted under two fixed words.
 *
 * Nothing in the program sends this table anywhere, and
 * TestTheCountsAreSentNowhere holds it to that.
 */

// ToolUsed is one tool's count.
type ToolUsed struct {
	// Name is the tool that ran.
	Name string `json:"name"`

	// Through is the merged tool the model called to reach it, or empty
	// when it was called by its own name.
	Through string `json:"through,omitempty"`

	Times int    `json:"times"`
	First string `json:"first"`
	Last  string `json:"last"`
}

// The two names everything that is not built in is counted under.
const (
	CountedSkill       = "(a skill)"
	CountedIntegration = "(an integration)"
)

// countable is the shape of a built-in tool's name. A last guard under the
// caller's own: nothing with a space, a path or a sentence in it is kept.
var countable = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)

// CountToolUse adds one call of a tool today. A name that does not look
// like a built-in tool's is not kept, and that is not an error.
func (d *DB) CountToolUse(name, through string) error {
	if name != CountedSkill && name != CountedIntegration && !countable.MatchString(name) {
		return nil
	}

	// The two fixed words stand for many names and were reached through
	// nothing worth keeping.
	if name == CountedSkill || name == CountedIntegration || (through != "" && !countable.MatchString(through)) {
		through = ""
	}

	if through == name {
		through = ""
	}

	day := time.Now().UTC().Format("2006-01-02")

	_, err := d.sql().Exec(`
		INSERT INTO tool_use (name, through, day, times) VALUES (?, ?, ?, 1)
		ON CONFLICT (name, through, day) DO UPDATE SET times = times + 1`, name, through, day)
	if err != nil {
		return fmt.Errorf("counting a call of %s: %w", name, err)
	}

	return nil
}

// ToolUse is every count, the most used first, then by name.
func (d *DB) ToolUse() ([]ToolUsed, error) {
	rows, err := d.sql().Query(`
		SELECT name, through, SUM(times), MIN(day), MAX(day)
		FROM tool_use GROUP BY name, through
		ORDER BY SUM(times) DESC, name, through`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ToolUsed{}

	for rows.Next() {
		var u ToolUsed

		if err := rows.Scan(&u.Name, &u.Through, &u.Times, &u.First, &u.Last); err != nil {
			return nil, err
		}

		out = append(out, u)
	}

	return out, rows.Err()
}

// ForgetToolUse empties the counts, for an owner who would rather not keep
// them. Says how many lines went.
func (d *DB) ForgetToolUse() (int64, error) {
	res, err := d.sql().Exec(`DELETE FROM tool_use`)
	if err != nil {
		return 0, err
	}

	return res.RowsAffected()
}

/*
 * ToolsRunBefore says which of these tools this brain has ever been asked
 * to run, from the two records every version kept: what was asked for
 * approval, and what was done.
 *
 * For the first start of 1.5.0: a group of tools somebody already used
 * stays switched on for them. Asked once per brain; the caller says when
 * that once is over with ChoreDone and MarkChore, after it has acted on the
 * answer, so that a first start that could not save the settings asks again
 * at the next one rather than leaving the groups off for good.
 */
func (d *DB) ToolsRunBefore(names []string) (map[string]bool, error) {
	ran := map[string]bool{}

	for _, table := range []string{"tool_invocations", "deeds"} {
		for _, name := range names {
			var n int

			// The table is one of two written here; the name is an argument.
			if err := d.sql().QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE tool = ?`, name).Scan(&n); err != nil {
				return nil, fmt.Errorf("reading %s: %w", table, err)
			}

			if n > 0 {
				ran[name] = true
			}
		}
	}

	return ran, nil
}

// ChoreDone is whether a one-time step has been done on this brain.
func (d *DB) ChoreDone(chore string) (bool, error) {
	var done int

	if err := d.sql().QueryRow(`SELECT COUNT(*) FROM chores WHERE name = ?`, chore).Scan(&done); err != nil {
		return false, fmt.Errorf("asking whether %s was done: %w", chore, err)
	}

	return done > 0, nil
}

// AnyChore is whether any one-time step has ever been done on this brain.
func (d *DB) AnyChore() (bool, error) {
	var done int

	if err := d.sql().QueryRow(`SELECT COUNT(*) FROM chores`).Scan(&done); err != nil {
		return false, fmt.Errorf("asking whether anything was done once: %w", err)
	}

	return done > 0, nil
}

// MarkChore writes down that a one-time step is done. Doing it twice is
// not an error.
func (d *DB) MarkChore(chore string) error {
	now := time.Now().UTC().Format(time.RFC3339)

	if _, err := d.sql().Exec(`INSERT OR IGNORE INTO chores (name, done_at) VALUES (?, ?)`, chore, now); err != nil {
		return fmt.Errorf("recording %s: %w", chore, err)
	}

	return nil
}
