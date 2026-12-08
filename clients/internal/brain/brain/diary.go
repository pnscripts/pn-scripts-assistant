package brain

import (
	"context"
	"fmt"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/speech"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * Reminders, and the part that makes them worth having: saying them.
 *
 * A reminder nobody is told about is a row in a table. The worker below is what
 * turns it into the brain speaking up, and it is deliberately the only thing in
 * this program that talks without being spoken to first.
 */

// diaryOf adapts the store to what the reminder tools need.
type diaryOf struct{ b *Brain }

func (d diaryOf) AddReminder(what string, at time.Time) (int64, string, error) {
	r, err := d.b.DB.AddReminder(what, at)
	if err != nil {
		return 0, "", err
	}

	return r.ID, at.Local().Format("Mon 2 Jan 15:04"), nil
}

func (d diaryOf) ListReminders(includePast bool) ([]tools.DiaryItem, error) {
	rows, err := d.b.DB.Reminders(includePast, 50)
	if err != nil {
		return nil, err
	}

	out := make([]tools.DiaryItem, 0, len(rows))

	for _, r := range rows {
		out = append(out, tools.DiaryItem{
			ID: r.ID, What: r.What, At: r.At, Said: r.SaidAt != nil,
		})
	}

	return out, nil
}

func (d diaryOf) ForgetReminder(id int64) error { return d.b.DB.ForgetReminder(id) }

// howOftenToCheckReminders is a compromise: often enough that "in a minute"
// means roughly a minute, rare enough to be free on a machine this busy.
const howOftenToCheckReminders = 20 * time.Second

/*
 * watchReminders says what is due, out loud.
 *
 * Marked as said only once it has actually been said, so a brain stopped
 * between the two still owes the reminder rather than having swallowed it. The
 * opposite order loses exactly the reminders that matter most: the ones due
 * when something went wrong.
 */
func (b *Brain) watchReminders(ctx context.Context) {
	ticker := time.NewTicker(howOftenToCheckReminders)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		due, err := b.DB.DueReminders(time.Now())
		if err != nil {
			b.Log.Warn("could not read reminders", "error", err)

			continue
		}

		for _, r := range due {
			if ctx.Err() != nil {
				return
			}

			// Not over the top of a conversation: waiting is better than
			// talking across somebody, and the reminder is still due after.
			if speech.Speaking() || speech.Recording() {
				break
			}

			if err := b.sayReminder(ctx, r); err != nil {
				b.Log.Warn("could not say a reminder", "id", r.ID, "error", err)

				continue
			}

			if err := b.DB.MarkReminderSaid(r.ID, r.At, time.Now()); err != nil {
				b.Log.Warn("said a reminder but could not record it", "id", r.ID, "error", err)
			}
		}
	}
}

// sayReminder says a reminder that is due; one a program set is said as
// its lines are, with cutting in by voice held (sayTheirs).
func (b *Brain) sayReminder(ctx context.Context, r store.Reminder) error {
	line := reminderLine(b.Cfg.Owner, r.What)

	// Within a time, as any line said when there is a gap: one that does
	// not end holds the voice, and for a program's, cutting in too.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	var err error

	if r.AskedBy != "" {
		err = sayTheirs(ctx, line)
	} else {
		err = speakAndWait(ctx, line)
	}

	// The voice gives up without an error when its turn never came: a
	// reminder whose time ran out is still owed, not said.
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}

	return err
}

// reminderLine is what is said when a reminder is due: addressed to the owner
// by name when there is one, and simply said when there is not, rather than
// beginning with a comma.
func reminderLine(owner, what string) string {
	if owner = strings.TrimSpace(owner); owner == "" {
		return "A reminder: " + what
	}

	return fmt.Sprintf("%s, a reminder: %s", owner, what)
}
