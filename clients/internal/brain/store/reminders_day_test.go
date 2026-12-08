package store

import (
	"testing"
	"time"
)

/*
 * The Day screen (interface 2.0, step 4): Done and Snooze on a reminder.
 * A reminder snoozed while it is being said is said again at its new time,
 * never swallowed by the mark of the earlier saying; one marked done is
 * not said; and a reminder that is not there is said so.
 */

func TestASnoozedReminderIsNotSwallowedByTheEarlierSaying(t *testing.T) {
	db := open(t)
	due := time.Now().Add(-time.Minute).Truncate(time.Second)

	r, err := db.AddReminder("call the bank", due)
	if err != nil {
		t.Fatal(err)
	}

	// The watcher read it as due, and is saying it ...
	owed, _ := db.DueReminders(time.Now())
	if len(owed) != 1 {
		t.Fatalf("owed %d, want 1", len(owed))
	}

	// ... while its person presses Snooze.
	later := time.Now().Add(time.Hour).Truncate(time.Second)
	if _, err := db.SnoozeReminder(r.ID, later); err != nil {
		t.Fatal(err)
	}

	// The watcher marks the reminder it said.
	if err := db.MarkReminderSaid(owed[0].ID, owed[0].At, time.Now()); err != nil {
		t.Fatal(err)
	}

	left, _ := db.Reminders(false, 10)
	if len(left) != 1 || !left[0].At.Equal(later) {
		t.Fatalf("after Snooze and the earlier saying: %+v, want one reminder at %v", left, later)
	}

	if owed, _ := db.DueReminders(later.Add(time.Second)); len(owed) != 1 {
		t.Fatalf("the snoozed reminder is not said at its new time: %d owed", len(owed))
	}
}

func TestADoneReminderIsNotSaidAndSnoozeBringsItBack(t *testing.T) {
	db := open(t)
	at := time.Now().Add(30 * time.Minute).Truncate(time.Second)

	r, _ := db.AddReminder("invoices to the accountant", at)

	if _, err := db.ReminderDone(r.ID, time.Now()); err != nil {
		t.Fatal(err)
	}

	if owed, _ := db.DueReminders(at.Add(time.Minute)); len(owed) != 0 {
		t.Fatalf("a reminder marked done is still owed: %+v", owed)
	}

	got, err := db.Reminder(r.ID)
	if err != nil || got.SaidAt == nil {
		t.Fatalf("done is not kept: %+v %v", got, err)
	}

	// Done twice is not an error, and does not move when it was done.
	first := *got.SaidAt
	if _, err := db.ReminderDone(r.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if again, _ := db.Reminder(r.ID); !again.SaidAt.Equal(first) {
		t.Fatalf("done again moved its time: %v, was %v", again.SaidAt, first)
	}

	back := at.Add(2 * time.Hour)
	if _, err := db.SnoozeReminder(r.ID, back); err != nil {
		t.Fatal(err)
	}

	if owed, _ := db.DueReminders(back.Add(time.Second)); len(owed) != 1 {
		t.Fatalf("Snooze did not bring a done reminder back: %d owed", len(owed))
	}
}

func TestAReminderThatIsNotThereIsSaidSo(t *testing.T) {
	db := open(t)

	if _, err := db.SnoozeReminder(404, time.Now()); err != ErrNoReminder {
		t.Fatalf("snooze of nothing: %v, want ErrNoReminder", err)
	}

	if _, err := db.ReminderDone(404, time.Now()); err != ErrNoReminder {
		t.Fatalf("done of nothing: %v, want ErrNoReminder", err)
	}

	if _, err := db.Reminder(404); err != ErrNoReminder {
		t.Fatalf("reading nothing: %v, want ErrNoReminder", err)
	}
}
