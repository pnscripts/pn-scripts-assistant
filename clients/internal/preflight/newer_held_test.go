package preflight

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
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

// Whoever reads how far a download is may end it, also while the other side
// sends nothing.
func TestTheReaderOfADownloadMayEndIt(t *testing.T) {
	hang := make(chan struct{})

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("a little"))
		w.(http.Flusher).Flush()

		select {
		case <-hang:
		case <-r.Context().Done():
		}
	}))
	defer ts.Close()
	defer close(hang)

	reader := &endsLater{}
	ended := make(chan error, 1)

	go func() {
		ended <- downloadVia(ts.Client(), ts.URL, filepath.Join(t.TempDir(), "archive"), expect{most: 1 << 20}, reader)
	}()

	time.Sleep(300 * time.Millisecond)

	select {
	case err := <-ended:
		t.Fatalf("it ended before it was asked to: %v", err)
	default:
	}

	reader.stop.Store(true)

	select {
	case err := <-ended:
		if !errors.Is(err, ErrPaused) {
			t.Errorf("it ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("it goes on")
	}
}

type endsLater struct{ stop atomic.Bool }

func (*endsLater) Write(b []byte) (int, error) { return len(b), nil }
func (e *endsLater) Stopped() bool             { return e.stop.Load() }
