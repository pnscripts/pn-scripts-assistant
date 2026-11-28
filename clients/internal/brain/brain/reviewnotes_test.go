package brain

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/otherprograms"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The notes of the whole-candidate review of 1.3.0 (27.11.2026), each as
 * the fault it was.
 */

/*
 * (1) "Discard them all", said or typed, also threw away what another
 * program had told the assistant to remember. That waits on its own card
 * in the window, listed first, and the person speaking was answering the
 * assistant about its own lessons: a sentence is not about the cards of
 * other programs, for a yes (as before) or for a no. A program could also
 * have the line said aloud itself and empty the list it was not shown.
 */
func TestDiscardingInWordsLeavesWhatAProgramToldWaiting(t *testing.T) {
	b := allowing(t, otherprograms.Remember)

	if err := b.RememberForOutside(claude, "Alex deploys on Fridays."); err != nil {
		t.Fatal(err)
	}

	told := proposed(t, b)[0]
	own, _ := b.DB.AddLesson(0, "Alex works from Sofia", learning.StatusProposed, "high", "")

	for _, sentence := range []string{"Discard them all.", "forget them"} {
		answer, handled := b.handleLessonInstruction(context.Background(), sentence)

		if sentence == "forget them" {
			// Only what a program told is left: the sentence is not about it.
			if handled {
				t.Errorf("%q was taken as an instruction about what a program told, and answered %q", sentence, answer)
			}

			continue
		}

		if !handled {
			t.Fatalf("%q with a lesson of its own waiting was not taken as an instruction", sentence)
		}

		// Nothing is promised about the card: saying it again does nothing.
		if strings.Contains(answer, "still waiting") || strings.Contains(answer, "say it again") {
			t.Errorf("the answer counts what a program told as waiting for the sentence: %q", answer)
		}
	}

	if l, _ := b.DB.Lesson(told.ID); l == nil || l.Status != learning.StatusProposed {
		t.Fatalf("what a program told was thrown away by words: %+v", l)
	}

	if l, _ := b.DB.Lesson(own); l == nil || l.Status != learning.StatusRejected {
		t.Fatalf("the assistant's own lesson was not discarded by the same sentence: %+v", l)
	}

	// Its card still decides it.
	if _, err := b.DecideLessonInTheWindow(context.Background(), told.ID, false); err != nil {
		t.Fatalf("a no on its card: %v", err)
	}

	if l, _ := b.DB.Lesson(told.ID); l.Status != learning.StatusRejected {
		t.Errorf("a no on its card did not discard it: %+v", l)
	}
}

// The whole list worked through in the background, for a no, leaves it too,
// and its count is the assistant's own.
func TestDiscardingTheWholeListLeavesWhatAProgramTold(t *testing.T) {
	b := allowing(t, otherprograms.Remember)

	for _, text := range []string{"x is y", "z is w"} {
		if err := b.RememberForOutside(claude, text); err != nil {
			t.Fatal(err)
		}
	}

	for i := 0; i < 3; i++ {
		b.DB.AddLesson(0, "a guess of its own", learning.StatusProposed, "low", "")
	}

	answer, err := b.workThroughTheQueue(context.Background(), false, 5)
	if err != nil {
		t.Fatal(err)
	}

	left := proposed(t, b)
	if len(left) != 2 || !ToldByAnotherProgram(left[0]) || !ToldByAnotherProgram(left[1]) {
		t.Fatalf("what waits after discarding the whole list: %+v", left)
	}

	if strings.Contains(answer, "5") {
		t.Errorf("the report counts what a program told among what was discarded: %q", answer)
	}

	if !strings.Contains(answer, "3") {
		t.Errorf("the report does not say the three of its own: %q", answer)
	}
}

/*
 * (3) The reminders of other programs were told apart by how their words
 * begin. A reminder of the person's own that begins the same way ("From
 * another program (...)", in either language) was taken away when the
 * switch went off, and counted against what programs may leave waiting.
 * Who set a reminder is kept with it now.
 */
func TestOnlyTheRemindersOfProgramsGoWithTheirSwitch(t *testing.T) {
	b := allowing(t, otherprograms.Remind)
	at := time.Now().Add(time.Hour)

	var own []int64

	for _, what := range []string{
		otherprograms.FromLineIn("", "my old phone", "charge it"),
		otherprograms.FromLineIn("bg", "старият телефон", "зареди го"),
	} {
		r, err := b.DB.AddReminder(what, at)
		if err != nil {
			t.Fatal(err)
		}

		own = append(own, r.ID)
	}

	// The person's own do not fill what programs may leave waiting.
	for i := 0; i < otherprograms.MostRemindersWaiting; i++ {
		if _, err := b.RemindForOutside(claude, "call the bank", at); err != nil {
			t.Fatalf("reminder %d of the program: %v", i, err)
		}
	}

	if err := b.AllowOutside(otherprograms.Remind, false); err != nil {
		t.Fatal(err)
	}

	left, err := b.DB.Reminders(false, 100)
	if err != nil {
		t.Fatal(err)
	}

	if len(left) != len(own) {
		t.Fatalf("after the switch went off %d reminders are left, want the person's own %d: %+v", len(left), len(own), left)
	}

	for i, r := range left {
		if r.ID != own[i] {
			t.Errorf("reminder %d left is not the person's own: %+v", i, r)
		}
	}
}

/*
 * A reminder 1.3.0 set for a program carries no mark of who set it. On the
 * first open it is known as the program's by its line on the record (the
 * same words, set by add_reminder with a program's name), never by its
 * words alone; the person's own that only begin the same way stay theirs.
 */
func TestRemindersA130BrainSetForProgramsAreKnownByTheRecord(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "brain.sqlite")

	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		db.Close()
		learning.SetBrainRoot("")
	})

	at := time.Now().Add(time.Hour)

	// As 1.3.0 wrote them (handover.go RemindForOutside).
	theirs, err := db.AddReminder(otherprograms.FromLineIn("", claude, "call the bank"), at)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.AddDeed(store.Deed{Tool: otherprograms.RemindTool, AskedBy: claude, Asked: "Reminder: call the bank",
		Summary: "Another program set a reminder", Result: "Reminder set for later.", Outcome: "done"}); err != nil {
		t.Fatal(err)
	}

	// The person's own, beginning the same way, with no such line.
	mine, err := db.AddReminder(otherprograms.FromLineIn("", "Claude Code", "renew the licence"), at)
	if err != nil {
		t.Fatal(err)
	}

	// And one whose words match a program's line but which a program never
	// set: the record says what was set, the words alone do not.
	alike, err := db.AddReminder("Reminder: call the bank", at)
	if err != nil {
		t.Fatal(err)
	}

	// The review of this fix: the same words under another name are the
	// person's (the name on the line is the one the program gave).
	sameWords, err := db.AddReminder(otherprograms.FromLineIn("", "Claude Code", "call the bank"), at)
	if err != nil {
		t.Fatal(err)
	}

	// And a line a program set an hour before is not one written now.
	if _, err := db.AddDeed(store.Deed{Tool: otherprograms.RemindTool, AskedBy: claude, Asked: "Reminder: water the plants",
		Summary: "Another program set a reminder", Outcome: "done", CreatedAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}

	later, err := db.AddReminder(otherprograms.FromLineIn("", claude, "water the plants"), at)
	if err != nil {
		t.Fatal(err)
	}

	// One line on the record names one reminder, not every copy of it.
	copied, err := db.AddReminder(otherprograms.FromLineIn("", claude, "call the bank"), at)
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Owner = "Alex"

	b := New(db, cfg, root, path, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := b.AllowOutside(otherprograms.Remind, true); err != nil {
		t.Fatal(err)
	}

	if err := b.AllowOutside(otherprograms.Remind, false); err != nil {
		t.Fatal(err)
	}

	left, err := db.Reminders(false, 10)
	if err != nil {
		t.Fatal(err)
	}

	ids := map[int64]bool{}
	for _, r := range left {
		ids[r.ID] = true
	}

	if ids[theirs.ID] {
		t.Errorf("the reminder 1.3.0 set for a program stayed after its switch went off")
	}

	if !ids[mine.ID] || !ids[alike.ID] || !ids[sameWords.ID] || !ids[later.ID] || !ids[copied.ID] || len(left) != 5 {
		t.Errorf("the person's own reminders did not all stay: %+v", left)
	}
}

/*
 * Seen in the window while proving (1): the answer to "Discard them all"
 * with two waiting read "Discarded 2 all 2.", and with one "Discarded one
 * one.": the number was said twice. Each case as it should read.
 */
func TestTheAnswerToDiscardingSaysTheNumberOnce(t *testing.T) {
	for _, c := range []struct {
		waiting int
		want    string
	}{
		{1, "Discarded it. I will not remember it."},
		{2, "Discarded both. I will not remember them."},
		{4, "Discarded all 4. I will not remember them."},
		{queuePage + 5, "Discarded 100. I will not remember them. 5 more are still waiting: say it again for the rest."},
	} {
		b := testBrain(t)

		for i := 0; i < c.waiting; i++ {
			b.DB.AddLesson(0, "a guess", learning.StatusProposed, "low", "")
		}

		answer, handled := b.handleLessonInstruction(context.Background(), "Discard them all.")
		if !handled || answer != c.want {
			t.Errorf("with %d waiting: %q (handled %v), want %q", c.waiting, answer, handled, c.want)
		}
	}
}
