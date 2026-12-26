package preflight

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Before the terms are accepted nothing is looked up, Ollama's newest version
// neither; after that it is.
func TestNothingIsLookedUpWhileHeld(t *testing.T) {
	asked := 0

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { asked++ }))
	defer ts.Close()

	held := true

	HoldLooksWhile(func() bool { return held })
	t.Cleanup(func() { looksHeld.Store(nil) })

	if got := withUpdateNote("1.0.0", ts.URL); got != "1.0.0" || asked != 0 {
		t.Errorf("held: %q, asked %d times", got, asked)
	}

	held = false

	if withUpdateNote("1.0.0", ts.URL); asked == 0 {
		t.Error("it is never looked up again")
	}
}

// Whoever reads how far a download is may end it.
func TestTheReaderOfADownloadMayEndIt(t *testing.T) {
	p := &progress{out: stopsAtOnce{}, every: time.Nanosecond}

	if _, err := p.Write([]byte("x")); err != ErrPaused {
		t.Errorf("it goes on: %v", err)
	}

	if _, err := (&progress{out: io.Discard, every: time.Nanosecond}).Write([]byte("x")); err != nil {
		t.Error(err)
	}
}

type stopsAtOnce struct{}

func (stopsAtOnce) Write([]byte) (int, error) { return 0, ErrPaused }
