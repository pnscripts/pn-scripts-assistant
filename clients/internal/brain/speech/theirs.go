package speech

import (
	"context"
	"sync"
)

/*
 * Holding cutting in while a line of another program is said.
 *
 * Listening goes on while the assistant talks, so its person can interrupt
 * it, and whatever is heard over the voice starts a turn. A line another
 * program had said aloud ("Discard them all") came back through the
 * microphone as if its person had said it: a short sentence is never judged
 * to be the assistant's own voice (LongEnoughToJudge), on purpose, because
 * short answers are what people give. So while such a line is said, the
 * recorder does as it does in a room too live to listen in: it waits until
 * the voice has stopped, and the warm-up after it covers the tail. That
 * costs interrupting those lines by voice only; the Stop button and Escape
 * still stop them.
 */
var cuttingIn struct {
	mu   sync.Mutex
	held int
}

// HoldCuttingIn holds cutting in by voice until the returned func is
// called; calling it again does nothing. Holds may overlap.
func HoldCuttingIn() (release func()) {
	cuttingIn.mu.Lock()
	cuttingIn.held++
	cuttingIn.mu.Unlock()

	var once sync.Once

	return func() {
		once.Do(func() {
			cuttingIn.mu.Lock()
			cuttingIn.held--
			cuttingIn.mu.Unlock()
		})
	}
}

// CuttingInHeld reports that what is heard over the voice must not start
// a turn: a line of another program is being said.
func CuttingInHeld() bool {
	cuttingIn.mu.Lock()
	defer cuttingIn.mu.Unlock()

	return cuttingIn.held > 0
}

// theirsKey marks a line handed to the voice as another program's.
type theirsKey struct{}

// Theirs marks what is said under ctx as another program's line (or a
// reminder a program set): SpeakAndWait holds cutting in while it is said.
func Theirs(ctx context.Context) context.Context {
	return context.WithValue(ctx, theirsKey{}, true)
}

// IsTheirs reports whether ctx carries a line of another program.
func IsTheirs(ctx context.Context) bool {
	theirs, _ := ctx.Value(theirsKey{}).(bool)

	return theirs
}
