package models

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// lines is a stand-in Ollama that sends a line of progress every so
// often, so many times, and then either says it is done or says nothing
// more until the asker hangs up.
func lines(t *testing.T, every time.Duration, count int, thenSilent bool) *httptest.Server {
	t.Helper()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flush := w.(http.Flusher)

		for i := 1; i <= count; i++ {
			json.NewEncoder(w).Encode(PullUpdate{Status: "pulling abc", Digest: "sha256:abc", Total: int64(count), Completed: int64(i)})
			flush.Flush()

			select {
			case <-r.Context().Done():
				return
			case <-time.After(every):
			}
		}

		if thenSilent {
			<-r.Context().Done()

			return
		}

		json.NewEncoder(w).Encode(PullUpdate{Status: "success"})
	}))

	t.Cleanup(func() {
		ts.CloseClientConnections()
		ts.Close()
	})

	return ts
}

// A model of several gigabytes on a slow line takes longer than any limit
// that suits a question. A download that keeps arriving is not cut for
// having taken long.
func TestADownloadThatKeepsArrivingIsNotCutForTakingLong(t *testing.T) {
	ts := lines(t, 40*time.Millisecond, 15, false)

	c := New(ts.URL)
	c.HTTP.Timeout = 150 * time.Millisecond

	last := int64(0)

	err := c.PullCounted(context.Background(), "small", func(u PullUpdate) { last = max(last, u.Completed) })
	if err != nil || last != 15 {
		t.Errorf("a download of 600 ms with a limit of 150 ms on questions: %v, got as far as %d of 15", err, last)
	}

	if c.HTTP.Timeout != 150*time.Millisecond {
		t.Error("the limit on everything else was changed")
	}
}

// One that sends nothing more is not waited for without end: it is
// stopped and said to have stalled, and what arrived is kept for the next
// try.
func TestADownloadThatGoesSilentIsStopped(t *testing.T) {
	was := silentFor
	silentFor = 200 * time.Millisecond

	t.Cleanup(func() { silentFor = was })

	ts := lines(t, 10*time.Millisecond, 3, true)

	c := New(ts.URL)

	done := make(chan error, 1)

	go func() { done <- c.PullCounted(context.Background(), "small", nil) }()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "nothing has arrived") {
			t.Errorf("a stalled download ended with %v", err)
		}

		// How long it waited depends on what it was waiting for (a line,
		// or Ollama's own work), so the reason names no length it may
		// not have waited.
		if err != nil && strings.ContainsAny(err.Error(), "0123456789") {
			t.Errorf("the reason names a length of time: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a download that sends nothing is still waited for after five seconds")
	}
}

// Stopping it from outside is still what it was: the asker's own reason.
func TestADownloadStoppedByTheAskerSaysSo(t *testing.T) {
	ts := lines(t, 10*time.Millisecond, 3, true)

	ctx, stop := context.WithCancel(context.Background())

	go func() {
		time.Sleep(100 * time.Millisecond)
		stop()
	}()

	err := New(ts.URL).PullCounted(ctx, "small", nil)
	if err == nil || strings.Contains(err.Error(), "nothing has arrived") {
		t.Errorf("a download the asker stopped ended with %v", err)
	}
}

// When every part has arrived Ollama checks it and says nothing while it
// does, for as long as the disk takes: a model of tens of gigabytes on a
// slow drive takes longer than any silence on a line may last. That quiet
// is work, not a stall.
func TestTheQuietWhileAModelIsCheckedIsNotAStall(t *testing.T) {
	was := silentFor
	silentFor = 150 * time.Millisecond

	t.Cleanup(func() { silentFor = was })

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flush := w.(http.Flusher)
		line := func(u PullUpdate) {
			json.NewEncoder(w).Encode(u)
			flush.Flush()
		}

		line(PullUpdate{Status: "pulling manifest"})
		line(PullUpdate{Status: "pulling abc", Digest: "sha256:abc", Total: 10, Completed: 10})
		line(PullUpdate{Status: "verifying sha256 digest"})

		select {
		case <-r.Context().Done():
			return
		case <-time.After(600 * time.Millisecond):
		}

		line(PullUpdate{Status: "success"})
	}))

	t.Cleanup(func() {
		ts.CloseClientConnections()
		ts.Close()
	})

	last := ""

	if err := New(ts.URL).PullCounted(context.Background(), "small", func(u PullUpdate) { last = u.Status }); err != nil || last != "success" {
		t.Errorf("a model being checked for 600 ms with a limit of 150 ms on silence: %v, last heard %q", err, last)
	}
}

// Before anything has arrived, and between parts, silence is still a stall.
func TestSilenceBeforeAnythingArrivedIsStillAStall(t *testing.T) {
	was := silentFor
	silentFor = 150 * time.Millisecond

	t.Cleanup(func() { silentFor = was })

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(PullUpdate{Status: "pulling manifest"})
		w.(http.Flusher).Flush()

		<-r.Context().Done()
	}))

	t.Cleanup(func() {
		ts.CloseClientConnections()
		ts.Close()
	})

	done := make(chan error, 1)

	go func() { done <- New(ts.URL).PullCounted(context.Background(), "small", nil) }()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "nothing has arrived") {
			t.Errorf("silence after the first line ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("silence after the first line is still waited for after five seconds")
	}
}
