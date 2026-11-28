package brain

import (
	"path"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/otherprograms"
	"pn-scripts-assistant/internal/brain/store"
)

// tidiedThe013Queue names the one-time tidy below in the brain's chores.
const tidiedThe013Queue = "1.0: readings of the knowledge folder queued by 0.13"

/*
 * tidyTheQueueOlderVersionsFilled clears what 0.13 left in the review queue,
 * once per brain.
 *
 * 0.13 never finished its own knowledge folder: it read the same guides every
 * ninety seconds and stored each reading again as a lesson waiting for a
 * person, with no check for one it already had. Past two hundred waiting,
 * reading stops on every drive (AsMuchAsAnyoneWillReview), and 1.0 stops new
 * ones but cannot unread the old: an upgraded brain would never read again.
 *
 * Only lessons still waiting whose source is a reading of the knowledge folder
 * are touched. Of those:
 *   - a repeat (same source and same words as one before it) is removed;
 *   - a reading of a skill, built in (pack-skills) or imported (skills), is
 *     removed: 1.0 does not read skills into memory at all (places);
 *   - each one left is filed the way 1.0 files that reading now
 *     (learning.Validator): validated when it is the brain's own guide or
 *     note and the file is there, rejected when the file is gone, still
 *     waiting only if 1.0 would ask a person too.
 * Everything else in the queue, a document's or a conversation's, still waits
 * for its owner exactly as it did.
 */
func (b *Brain) tidyTheQueueOlderVersionsFilled() {
	if b.DB == nil {
		return
	}

	seen := map[string]bool{}

	var v learning.Validator

	done, err := b.DB.TidyLessonsOnce(tidiedThe013Queue, "reading:"+learning.OwnKnowledge, func(l store.Lesson) string {
		rest := strings.TrimPrefix(strings.TrimPrefix(l.Source, "reading:"), learning.OwnKnowledge)
		clean := strings.TrimPrefix(path.Clean("/"+rest), "/")

		for _, theirs := range learning.NotOwnKnowledge {
			if strings.HasPrefix(clean, theirs) {
				return store.TidyDelete
			}
		}

		key := l.Source + "\x00" + l.Content
		if seen[key] {
			return store.TidyDelete
		}

		seen[key] = true

		if status := v.StatusFor(l.Source); status != learning.StatusProposed {
			return status
		}

		return ""
	})
	if err != nil {
		b.Log.Warn("could not tidy the review queue an older version filled", "error", err)

		return
	}

	if len(done) > 0 {
		b.Log.Info("tidied the review queue an older version filled",
			"removed", done[store.TidyDelete],
			"filed as checked", done[learning.StatusValidated],
			"gone", done[learning.StatusRejected])
	}
}

// forgotTheActionCommands names the one-time tidy below in the brain's chores.
const forgotTheActionCommands = "1.3.1: commands of actions on the record, written by 1.3.0"

/*
 * forgetTheActionCommands1_3_0Wrote clears the command behind each action
 * 1.3.0 wrote into "What I did" ("Command: <the line>"), once per brain.
 * The record is read by programs on this computer and by paired devices;
 * the command is the window's alone (ASSISTANT-ACTION-COMMAND-RECORD-1127).
 * The line keeps the action's name in its summary.
 */
func (b *Brain) forgetTheActionCommands1_3_0Wrote() {
	if b.DB == nil {
		return
	}

	n, err := b.DB.ClearDeedsAskedOnce(forgotTheActionCommands, ActionsTool, "Command: ")
	if err != nil {
		b.Log.Warn("could not take the commands of actions off the record", "error", err)

		return
	}

	if n > 0 {
		b.Log.Info("took the commands of actions off the record", "lines", n)
	}
}

// namedTheReminders names the one-time tidy below in the brain's chores.
const namedTheReminders = "1.3.1: who set the reminders 1.3.0 set for other programs"

/*
 * nameTheReminders1_3_0Set writes which program set each reminder 1.3.0
 * set for one and has not said yet, once per brain. 1.3.0 kept no such
 * mark and told them apart by how their words begin, so a reminder of the
 * person's own beginning the same way went with the programs' switch.
 *
 * Known by the record, never by the words alone: a reminder is a
 * program's when its words are the program line 1.3.0 wrote ("From another
 * program (<name>): <words>") and "What I did" holds add_reminder asked by
 * that program with "Reminder: <words>", written in the same moment. 1.3.0 took a reminder back when its line
 * could not be written, so every reminder it set for a program has one;
 * the record keeps half a year, and 1.3.0 is younger.
 */
/*
 * setTogether reports that a reminder is the one a line of the record
 * says a program set: the line names the same program in either language
 * (the name on a reminder is the one the program gave, so the same words
 * under another name are the person's), and the two were written within
 * moments of each other, as RemindForOutside writes them. Each line names
 * one reminder (review of this fix).
 */
func setTogether(r store.Reminder, d store.Deed) bool {
	words, _ := otherprograms.ProgramLineWords(r.What)

	if r.What != otherprograms.FromLineIn("", d.AskedBy, words) && r.What != otherprograms.FromLineIn("bg", d.AskedBy, words) {
		return false
	}

	apart := d.CreatedAt.Sub(r.CreatedAt)

	return apart > -2*time.Second && apart < 10*time.Second
}

func (b *Brain) nameTheReminders1_3_0Set() {
	if b.DB == nil {
		return
	}

	deeds, err := b.DB.Deeds(store.DeedFilter{Outside: true, Tool: otherprograms.RemindTool, Limit: 1000})
	if err != nil {
		b.Log.Warn("could not read the record to name who set the reminders", "error", err)

		return
	}

	// By the program's words: the lines on the record not yet matched.
	set := map[string][]store.Deed{}

	for _, d := range deeds {
		if d.Outcome == agent.DeedDone && d.AskedBy != "" && strings.HasPrefix(d.Asked, "Reminder: ") {
			words := strings.TrimPrefix(d.Asked, "Reminder: ")
			set[words] = append(set[words], d)
		}
	}

	n, err := b.DB.NameRemindersOnce(namedTheReminders, func(r store.Reminder) string {
		words, ok := otherprograms.ProgramLineWords(r.What)
		if !ok {
			return ""
		}

		for i, d := range set[words] {
			if !setTogether(r, d) {
				continue
			}

			set[words] = append(set[words][:i:i], set[words][i+1:]...)

			return d.AskedBy
		}

		return ""
	})
	if err != nil {
		b.Log.Warn("could not name who set the reminders of other programs", "error", err)

		return
	}

	if n > 0 {
		b.Log.Info("named who set the reminders of other programs", "reminders", n)
	}
}
