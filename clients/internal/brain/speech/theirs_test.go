package speech

import (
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
