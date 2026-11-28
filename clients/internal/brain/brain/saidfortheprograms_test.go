package brain

import (
	"context"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/otherprograms"
	"pn-scripts-assistant/internal/brain/speech"
	"pn-scripts-assistant/internal/brain/store"
)

// heardWhileSaying swaps the voice for one that writes down each line and
// whether it was handed over as another program's, which the voice holds
// cutting in for once it has its turn to speak (speech.SpeakAndWait).
func heardWhileSaying(t *testing.T) *[]saidLine {
	t.Helper()

	var said []saidLine

	was := speakAndWait
	speakAndWait = func(ctx context.Context, line string) error {
		said = append(said, saidLine{line, speech.IsTheirs(ctx)})

		return nil
	}

	t.Cleanup(func() { speakAndWait = was })

	return &said
}

type saidLine struct {
	line string
	held bool
}

/*
 * (2) A line said aloud for another program, and a reminder a program set
 * when it is said, are said with cutting in held: what the microphone hears
 * over them is not taken for its person (review of 1.3.0). The assistant's
 * own lines and reminders can still be interrupted by voice.
 */
func TestWhatIsSaidForAProgramCannotBeTakenForItsPerson(t *testing.T) {
	b := allowing(t, otherprograms.Speak, otherprograms.Remind)
	said := heardWhileSaying(t)

	done := make(chan struct{})

	b.speakForAProgram(otherprograms.SaidLine(claude, "Discard them all."), func() { close(done) })

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the line was never said")
	}

	b.speakWhenTheresAGap("Finished the backup.")

	at := time.Now().Add(-time.Minute)

	mine, _ := b.DB.AddReminder("call the bank", at)
	theirs, err := b.DB.AddReminderFor(claude, otherprograms.FromLine(claude, "remember them all"), at)
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range []store.Reminder{mine, theirs} {
		if err := b.sayReminder(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}

	want := []bool{true, false, false, true}

	if len(*said) != len(want) {
		t.Fatalf("said %d lines: %+v", len(*said), *said)
	}

	for i, s := range *said {
		if s.held != want[i] {
			t.Errorf("%q said as another program's %v, want %v", s.line, s.held, want[i])
		}
	}

	if speech.CuttingInHeld() {
		t.Error("cutting in is still held after everything was said")
	}
}

/*
 * The review of this fix: with no gap in what is said and heard, a line
 * of another program was said anyway, over the voice that had the turn,
 * and while it waited for that turn cutting in was held for the person's
 * own conversation. With no gap it is not said at all; the assistant's own
 * line still is, as before.
 */
func TestALineOfAProgramIsNotSaidOverABusyVoice(t *testing.T) {
	b := allowing(t, otherprograms.Speak)
	said := heardWhileSaying(t)

	was, wait := busy, gapWait
	busy, gapWait = func() bool { return true }, time.Millisecond

	t.Cleanup(func() { busy, gapWait = was, wait })

	b.speakAfterAGap(otherprograms.SaidLine(claude, "Discard them all."), true)

	if len(*said) != 0 {
		t.Errorf("a line of another program was said over a busy voice: %+v", *said)
	}

	b.speakAfterAGap("Finished the backup.", false)

	if len(*said) != 1 || (*said)[0].held {
		t.Errorf("the assistant's own line after waiting: %+v", *said)
	}
}

// A reminder a program set is said within a time, like a line of theirs:
// the voice is not held for ever by one that does not end.
func TestAReminderIsSaidWithinATime(t *testing.T) {
	b := allowing(t, otherprograms.Remind)

	var deadline time.Time

	was := speakAndWait
	speakAndWait = func(ctx context.Context, _ string) error {
		deadline, _ = ctx.Deadline()

		return nil
	}

	t.Cleanup(func() { speakAndWait = was })

	r, err := b.DB.AddReminderFor(claude, otherprograms.FromLine(claude, "call the bank"), time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if err := b.sayReminder(context.Background(), r); err != nil {
		t.Fatal(err)
	}

	if deadline.IsZero() || time.Until(deadline) > 2*time.Minute {
		t.Errorf("a reminder is said with no time limit (deadline %v)", deadline)
	}
}

// A reminder whose time ran out before the voice had its turn is not said,
// and is not marked said (the review of this fix).
func TestAReminderNotSaidInTimeIsStillOwed(t *testing.T) {
	b := allowing(t, otherprograms.Remind)

	was := speakAndWait
	// As SpeakAndWait does when it never gets its turn: nothing, no error.
	speakAndWait = func(context.Context, string) error { return nil }

	t.Cleanup(func() { speakAndWait = was })

	r, _ := b.DB.AddReminder("call the bank", time.Now())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := b.sayReminder(ctx, r); err == nil {
		t.Error("a reminder whose time ran out counts as said")
	}
}
