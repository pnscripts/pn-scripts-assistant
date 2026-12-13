package speech

import (
	"strings"
	"testing"
)

/*
 * For "Read aloud" under an answer (the speak route): whether a text is
 * longer than the voice says at once, by the same tidying Readable does, and
 * how many times the voice was stopped, so one utterance can tell that it
 * was cut although the mark Interrupted stays set until the next spoken
 * turn.
 */
func TestCutShortSaysWhenOnlyTheBeginningIsRead(t *testing.T) {
	long := strings.Repeat("This sentence is here to be long. ", 40)

	for text, want := range map[string]bool{
		"":             false,
		"Hello there.": false,
		long:           true,
		// Tidied first: a link and a block of code are a few words aloud.
		"See https://example.org/" + strings.Repeat("a", 700) + " for more.":  false,
		"```\n" + strings.Repeat("x = 1\n", 200) + "```\nThat is the script.": false,
		strings.Repeat("я", MaxSpokenChars):                                   false,
		strings.Repeat("я", MaxSpokenChars+1):                                 true,
	} {
		if got := CutShort(text); got != want {
			t.Errorf("CutShort(%.40q…) = %v, want %v", text, got, want)
		}

		if got, read := CutShort(text), len([]rune(Readable(text))); got && read > MaxSpokenChars {
			t.Errorf("%.40q…: called cut and still read whole (%d)", text, read)
		}
	}
}

func TestInterruptsCountsEveryStop(t *testing.T) {
	before := Interrupts()

	Interrupt()

	if Interrupts() != before+1 {
		t.Fatalf("one stop counted as %d", Interrupts()-before)
	}

	// The mark is cleared by the next spoken turn; the count is not.
	ClearInterrupt()
	Interrupt()

	if Interrupts() != before+2 || !Interrupted() {
		t.Errorf("after a second stop: %d counted, interrupted %v", Interrupts()-before, Interrupted())
	}

	ClearInterrupt()
}
