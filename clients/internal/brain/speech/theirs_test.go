package speech

import (
	"context"
	"os"
	"strings"
	"testing"
)

/*
 * A line said for another program cannot be cut into by what the
 * microphone hears (review of 1.3.0).
 *
 * Listening goes on while the assistant talks, so a person can interrupt
 * it, and whatever is heard over the voice starts a turn. A line another
 * program has said aloud ("Discard them all", "Remember that ...") would
 * come back through the microphone as if its person had said it, and a
 * short sentence is never judged to be its own voice (LongEnoughToJudge).
 * While such a line is said, cutting in is held, as in a room too live to
 * listen in; the person still has the Stop button and Escape.
 */
func TestCuttingInIsHeldWhileALineOfAnotherProgramIsSaid(t *testing.T) {
	if CuttingInHeld() {
		t.Fatal("cutting in is held with nothing said")
	}

	first := HoldCuttingIn()
	second := HoldCuttingIn()

	if !CuttingInHeld() {
		t.Fatal("cutting in is not held while a line of another program is said")
	}

	// One finished while another is still said: still held.
	first()
	first()

	if !CuttingInHeld() {
		t.Error("cutting in came back while a line was still being said")
	}

	second()

	if CuttingInHeld() {
		t.Error("cutting in stayed held after every line was said")
	}
}

// The recorder asks, at the one place where what it hears over the voice
// becomes the start of a turn.
func TestTheRecorderAsksBeforeLettingAnybodyCutIn(t *testing.T) {
	source, err := os.ReadFile("vad.go")
	if err != nil {
		t.Fatal(err)
	}

	s := string(source)

	speaking := strings.Index(s, "if Speaking() {")
	interrupt := strings.Index(s, "Interrupt()")

	if speaking < 0 || interrupt < speaking {
		t.Fatal("the recorder's handling of its own voice has moved; this test is out of date")
	}

	if !strings.Contains(s[speaking:interrupt], "CuttingInHeld()") {
		t.Error("the recorder lets what it hears over a line of another program start a turn")
	}
}

// A line handed to the voice as another program's says so, and nothing
// else does.
func TestALineIsMarkedAsAnotherProgramsOnlyWhenItIs(t *testing.T) {
	if IsTheirs(context.Background()) {
		t.Error("an ordinary line counts as another program's")
	}

	if !IsTheirs(Theirs(context.Background())) {
		t.Error("a line marked as another program's does not count as one")
	}
}

/*
 * The voice holds cutting in for another program's line only once it has
 * its turn to speak: held while it waits, the person could not interrupt
 * whatever had the turn, the assistant's own answer included (review of
 * this fix).
 */
func TestTheVoiceHoldsCuttingInOnlyOnceItHasItsTurn(t *testing.T) {
	source, err := os.ReadFile("speech.go")
	if err != nil {
		t.Fatal(err)
	}

	s := string(source)

	at := strings.Index(s, "func SpeakAndWait(ctx context.Context, text string) error {")
	if at < 0 {
		t.Fatal("SpeakAndWait has moved; this test is out of date")
	}

	body := s[at:]
	if end := strings.Index(body, "\nfunc "); end > 0 {
		body = body[:end]
	}

	turn := strings.Index(body, "waitToSpeak(ctx)")
	hold := strings.Index(body, "HoldCuttingIn()")

	if turn < 0 || hold < 0 || hold < turn || !strings.Contains(body[turn:hold], "IsTheirs(ctx)") {
		t.Error("SpeakAndWait does not hold cutting in for another program's line once it has its turn")
	}
}

/*
 * What was recorded while another program's line was said is not handed
 * to the recogniser with what the person says after it (review of this
 * fix): the turn is kept from where the line ended, or from where the
 * person cut in if that was later.
 */
func TestWhatWasRecordedOverALineOfAnotherProgramIsNotTranscribed(t *testing.T) {
	for _, c := range []struct {
		turn  Turn
		from  int64
		cutIn bool
	}{
		{Turn{}, 0, false},
		{Turn{HeardFrom: 9000}, 9000, false},
		{Turn{CutInAt: 4000}, 4000, true},
		{Turn{CutInAt: 4000, HeardFrom: 9000}, 9000, true},
		{Turn{CutInAt: 12000, HeardFrom: 9000}, 12000, true},
	} {
		if from, cutIn := keptFrom(c.turn); from != c.from || cutIn != c.cutIn {
			t.Errorf("%+v: kept from %d (cut in %v), want %d (%v)", c.turn, from, cutIn, c.from, c.cutIn)
		}
	}

	source, err := os.ReadFile("vad.go")
	if err != nil {
		t.Fatal(err)
	}

	s := string(source)

	held := strings.Index(s, "if RoomIsTooLive() || CuttingInHeld() {")
	if held < 0 {
		t.Fatal("the recorder's held branch has moved; this test is out of date")
	}

	branch := s[held:]
	if end := strings.Index(branch, "continue"); end > 0 {
		branch = branch[:end]
	}

	if !strings.Contains(branch, "turn.HeardFrom = offset") {
		t.Error("the recorder keeps what it heard over another program's line in the turn")
	}
}
