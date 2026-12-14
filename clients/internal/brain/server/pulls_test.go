package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
)

/*
 * A model's download with its numbers, paused and continued (pulls.go).
 *
 * Ollama is stood in for by a server here, never the real one: it sends a
 * part of 1000 bytes a hundred at a time, keeps what it has sent when the
 * asker hangs up (as Ollama keeps what has arrived), and carries on from
 * there the next time it is asked for the same model.
 */
type standInOllama struct {
	mu sync.Mutex

	have    int64   // bytes "on disk"
	starts  []int64 // where each download began
	hungUp  int     // downloads the asker stopped
	hold    chan struct{}
	stepsAt time.Duration
}

func (o *standInOllama) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/pull" {
		http.NotFound(w, r)

		return
	}

	o.mu.Lock()
	o.starts = append(o.starts, o.have)
	o.mu.Unlock()

	flush := w.(http.Flusher)
	line := func(v any) {
		json.NewEncoder(w).Encode(v)
		flush.Flush()
	}

	line(map[string]any{"status": "pulling manifest"})

	for {
		o.mu.Lock()
		have := o.have
		o.mu.Unlock()

		line(map[string]any{"status": "pulling abc", "digest": "sha256:abc", "total": 1000, "completed": have})

		if have >= 1000 {
			break
		}

		select {
		case <-r.Context().Done():
			o.mu.Lock()
			o.hungUp++
			o.mu.Unlock()

			return
		case <-o.hold:
		case <-time.After(o.stepsAt):
		}

		o.mu.Lock()
		o.have += 100
		o.mu.Unlock()
	}

	line(map[string]any{"status": "success"})
}

func withStandInOllama(t *testing.T) (*Server, *standInOllama) {
	t.Helper()

	ollama := &standInOllama{hold: make(chan struct{}), stepsAt: time.Hour}

	ts := httptest.NewServer(ollama)
	t.Cleanup(ts.Close)

	s := plain(t, config.ReachHere)

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.OllamaURL = ts.URL }); err != nil {
		t.Fatal(err)
	}

	return s, ollama
}

type pullsAnswer struct {
	Pulls []struct {
		Name    string `json:"name"`
		Percent int    `json:"percent"`
		Done    int64  `json:"done"`
		Total   int64  `json:"total"`
		Left    *int   `json:"seconds_left"`
		Paused  bool   `json:"paused"`
		Failed  bool   `json:"failed"`
	} `json:"pulls"`
}

func pullsNow(t *testing.T, s *Server) pullsAnswer {
	t.Helper()

	var out pullsAnswer

	w := tell(s, "GET", "/api/pulls", "127.0.0.1:5555", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("the downloads could not be read: %d %s", w.Code, w.Body)
	}

	json.Unmarshal(w.Body.Bytes(), &out)

	return out
}

// until waits for something a download does on its own time.
func until(t *testing.T, what string, is func() bool) {
	t.Helper()

	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(5 * time.Millisecond) {
		if is() {
			return
		}
	}

	t.Fatalf("never happened: %s", what)
}

func TestADownloadSaysHowFarItIsAndPausesAndContinues(t *testing.T) {
	s, ollama := withStandInOllama(t)

	if got := pullsNow(t, s); len(got.Pulls) != 0 {
		t.Fatalf("downloads before any was asked for: %+v", got)
	}

	if w := tell(s, "POST", "/api/models/pull", "127.0.0.1:5555", `{"name":"small"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("the download did not start: %d %s", w.Code, w.Body)
	}

	// Three hundred of a thousand bytes.
	for i := 0; i < 3; i++ {
		ollama.hold <- struct{}{}
	}

	until(t, "30 % is shown", func() bool {
		got := pullsNow(t, s)

		return len(got.Pulls) == 1 && got.Pulls[0].Percent == 30
	})

	got := pullsNow(t, s).Pulls[0]

	if got.Name != "small" || got.Done != 300 || got.Total != 1000 || got.Paused || got.Failed {
		t.Errorf("a download under way: %+v", got)
	}

	// Paused: the asking stops, and it is said to be paused with what it has.
	if w := tell(s, "POST", "/api/models/pull/pause", "127.0.0.1:5555", `{"name":"small"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("the download was not paused: %d %s", w.Code, w.Body)
	}

	until(t, "the stand-in sees the asker hang up", func() bool {
		ollama.mu.Lock()
		defer ollama.mu.Unlock()

		return ollama.hungUp == 1
	})

	until(t, "it is shown as paused", func() bool {
		got := pullsNow(t, s)

		return len(got.Pulls) == 1 && got.Pulls[0].Paused
	})

	got = pullsNow(t, s).Pulls[0]

	if got.Percent != 30 || got.Failed || got.Left != nil {
		t.Errorf("a paused download: %+v", got)
	}

	// A pause is not a failure on the Settings screen either.
	if coming, failed := s.pulls.state("small"); coming || failed {
		t.Errorf("a paused download is shown as coming %v, failed %v", coming, failed)
	}

	// Continued: asked for again, and Ollama carries on from what it has.
	if w := tell(s, "POST", "/api/models/pull", "127.0.0.1:5555", `{"name":"small"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("the download did not continue: %d %s", w.Code, w.Body)
	}

	until(t, "the stand-in is asked again", func() bool {
		ollama.mu.Lock()
		defer ollama.mu.Unlock()

		return len(ollama.starts) == 2
	})

	ollama.mu.Lock()
	starts := fmt.Sprint(ollama.starts)
	ollama.mu.Unlock()

	if starts != "[0 300]" {
		t.Errorf("the downloads began at %s, want the second where the first stopped", starts)
	}

	until(t, "it is shown as under way again", func() bool {
		got := pullsNow(t, s)

		return len(got.Pulls) == 1 && !got.Pulls[0].Paused && got.Pulls[0].Percent >= 30
	})

	for i := 0; i < 7; i++ {
		ollama.hold <- struct{}{}
	}

	// Finished: nothing is under way any more.
	until(t, "the finished download is gone", func() bool { return len(pullsNow(t, s).Pulls) == 0 })

	if coming, failed := s.pulls.state("small"); coming || failed {
		t.Errorf("a finished download is shown as coming %v, failed %v", coming, failed)
	}
}

func TestPausingWhatIsNotComingIsRefused(t *testing.T) {
	s, _ := withStandInOllama(t)

	if w := tell(s, "POST", "/api/models/pull/pause", "127.0.0.1:5555", `{"name":"nothing"}`, windowKey); w.Code != http.StatusBadRequest {
		t.Errorf("pausing a download that is not under way: %d %s", w.Code, w.Body)
	}

	// And a device elsewhere pauses nothing: models are changed at the computer.
	if !decisionRoute("/api/models/pull/pause") {
		t.Error("pausing a download is not kept to the computer")
	}
}

/*
 * The time left is said only from speed that was measured: bytes that
 * arrived over at least a few seconds. Before that, and when nothing
 * arrives, nothing is said.
 */
func TestTheTimeLeftIsOnlyEverMeasured(t *testing.T) {
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	var p pull

	p.total = 1000

	if _, known := p.secondsLeft(start); known {
		t.Error("time left was said before anything arrived")
	}

	p.note(100, start)
	p.note(150, start.Add(time.Second))

	if _, known := p.secondsLeft(start.Add(time.Second)); known {
		t.Error("time left was said from one second of measuring")
	}

	// 100 bytes a second over five seconds, 400 left: four seconds.
	for i := 2; i <= 5; i++ {
		p.note(100+int64(i)*100, start.Add(time.Duration(i)*time.Second))
	}

	if left, known := p.secondsLeft(start.Add(5 * time.Second)); !known || left != 4 {
		t.Errorf("time left %d (known %v), want 4", left, known)
	}

	// Nothing more arrives for a long while: the old speed is not believed.
	if _, known := p.secondsLeft(start.Add(2 * time.Minute)); known {
		t.Error("time left was said from speed measured two minutes ago")
	}

	// Carrying on after a pause starts measuring again.
	p.forgetSpeed()

	if _, known := p.secondsLeft(start.Add(6 * time.Second)); known {
		t.Error("time left was said from before the pause")
	}
}

// The percent is of the parts Ollama has named so far, all of them.
func TestThePercentCountsEveryPart(t *testing.T) {
	var p pull

	now := time.Now()

	p.part("sha256:a", 500, 1000, now)
	p.part("sha256:b", 0, 1000, now)

	if p.percent() != 25 {
		t.Errorf("500 of 2000 bytes is shown as %d %%", p.percent())
	}

	p.part("sha256:a", 1000, 1000, now)
	p.part("sha256:b", 1000, 1000, now)

	if p.percent() != 100 {
		t.Errorf("all of it is shown as %d %%", p.percent())
	}

	var none pull

	if none.percent() != 0 {
		t.Errorf("nothing named yet is shown as %d %%", none.percent())
	}
}
