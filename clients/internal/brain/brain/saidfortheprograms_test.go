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
// whether cutting in was held while it was said.
func heardWhileSaying(t *testing.T) *[]saidLine {
	t.Helper()

	var said []saidLine

	was := speakAndWait
	speakAndWait = func(_ context.Context, line string) error {
		said = append(said, saidLine{line, speech.CuttingInHeld()})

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
			t.Errorf("%q said with cutting in held %v, want %v", s.line, s.held, want[i])
		}
	}

	if speech.CuttingInHeld() {
		t.Error("cutting in is still held after everything was said")
	}
}
