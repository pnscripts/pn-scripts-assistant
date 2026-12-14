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
	"pn-scripts-assistant/internal/brain/models"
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

	var asked struct {
		Name string `json:"name"`
	}

	json.NewDecoder(r.Body).Decode(&asked)

	// A model nobody has: refused, as Ollama refuses a name it cannot find.
	if asked.Name == "nosuch" {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "pull model manifest: file does not exist"})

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

	// A test that fails half way leaves a download waiting on the stand-in:
	// it is hung up on, so that closing does not wait for it for ever.
	t.Cleanup(func() {
		ts.CloseClientConnections()
		ts.Close()
	})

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

	p.part("sha256:b", 0, 1000, now)
	p.part("sha256:a", 500, 1000, now)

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

/* ---------- what the review of be8c83b found ---------- */

// Ollama names the parts of a model one after the other, so what is left
// grows while it comes. The percent said does not go back for that, and
// while the download still comes it is not said to be whole.
func TestThePercentNeverStepsBack(t *testing.T) {
	var p pull

	now := time.Now()

	p.part("sha256:a", 900, 1000, now)

	if p.percent() != 90 {
		t.Fatalf("900 of 1000 is shown as %d %%", p.percent())
	}

	p.part("sha256:b", 0, 1000, now)

	if p.percent() != 90 {
		t.Errorf("a second part was named and the percent went from 90 to %d", p.percent())
	}

	p.part("sha256:a", 1000, 1000, now)
	p.part("sha256:b", 900, 1000, now)

	if p.percent() != 95 {
		t.Errorf("1900 of 2000 is shown as %d %%", p.percent())
	}

	// Every part named so far is here, and Ollama has not said it is done:
	// another part may follow.
	var all pulls

	all.begin("two", func() {})
	all.part("two", models.PullUpdate{Digest: "sha256:a", Total: 1000, Completed: 1000})

	if got := all.list(time.Now()); len(got) != 1 || got[0].Percent != 99 {
		t.Errorf("a download that is still coming is shown as %+v", got)
	}
}

// "Continue" pressed while the pause before it is still landing is not
// answered "started" with nothing started: it waits for the pause and
// begins again.
func TestContinuePressedWhileAPauseLandsStartsAgain(t *testing.T) {
	s, ollama := withStandInOllama(t)

	// A download that was told to pause and has not stopped yet.
	if !s.pulls.begin("small", func() {}) || !s.pulls.pause("small") {
		t.Fatal("the download could not be set up")
	}

	go func() {
		time.Sleep(150 * time.Millisecond)
		s.pulls.end("small", true)
	}()

	if w := tell(s, "POST", "/api/models/pull", "127.0.0.1:5555", `{"name":"small"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("continue was refused: %d %s", w.Code, w.Body)
	}

	until(t, "Ollama is asked again", func() bool {
		ollama.mu.Lock()
		defer ollama.mu.Unlock()

		return len(ollama.starts) == 1
	})

	if got := pullsNow(t, s); len(got.Pulls) != 1 || got.Pulls[0].Paused || got.Pulls[0].Failed {
		t.Errorf("after continue the download is %+v", got)
	}

	// Let it end, so nothing of it is left running.
	for i := 0; i < 10; i++ {
		ollama.hold <- struct{}{}
	}

	until(t, "the download ends", func() bool { return len(pullsNow(t, s).Pulls) == 0 })
}

// A download that never began (a name Ollama does not know) is no card
// to pause or continue; the list of models says it did not work. And a
// card of one that stopped can be put away.
func TestWhatNeverBeganIsNoCardAndAStoppedOneCanBePutAway(t *testing.T) {
	s, ollama := withStandInOllama(t)

	if w := tell(s, "POST", "/api/models/pull", "127.0.0.1:5555", `{"name":"nosuch"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}

	until(t, "the download is known to have failed", func() bool {
		_, failed := s.pulls.state("nosuch")

		return failed
	})

	if got := pullsNow(t, s); len(got.Pulls) != 0 {
		t.Errorf("a download of which nothing arrived is a card: %+v", got)
	}

	// One that is coming cannot be put away, one that is paused can.
	tell(s, "POST", "/api/models/pull", "127.0.0.1:5555", `{"name":"small"}`, windowKey)

	ollama.hold <- struct{}{}

	until(t, "10 % is shown", func() bool {
		got := pullsNow(t, s)

		return len(got.Pulls) == 1 && got.Pulls[0].Percent == 10
	})

	if w := tell(s, "POST", "/api/models/pull/forget", "127.0.0.1:5555", `{"name":"small"}`, windowKey); w.Code != http.StatusBadRequest {
		t.Errorf("a download that is coming was put away (%d)", w.Code)
	}

	tell(s, "POST", "/api/models/pull/pause", "127.0.0.1:5555", `{"name":"small"}`, windowKey)

	until(t, "it is paused", func() bool {
		got := pullsNow(t, s)

		return len(got.Pulls) == 1 && got.Pulls[0].Paused && !s.pulls.coming("small")
	})

	if w := tell(s, "POST", "/api/models/pull/forget", "127.0.0.1:5555", `{"name":"small"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("a paused download was not put away: %d %s", w.Code, w.Body)
	}

	if got := pullsNow(t, s); len(got.Pulls) != 0 {
		t.Errorf("put away, and still a card: %+v", got)
	}

	// Put away is put away: there is nothing to put away twice.
	if w := tell(s, "POST", "/api/models/pull/forget", "127.0.0.1:5555", `{"name":"small"}`, windowKey); w.Code != http.StatusBadRequest {
		t.Errorf("a download that is not there was put away again (%d)", w.Code)
	}

	// Asked for again, Ollama carries on from what it kept.
	tell(s, "POST", "/api/models/pull", "127.0.0.1:5555", `{"name":"small"}`, windowKey)

	until(t, "it carries on from the tenth", func() bool {
		ollama.mu.Lock()
		defer ollama.mu.Unlock()

		return len(ollama.starts) == 2 && ollama.starts[1] == 100
	})

	for i := 0; i < 9; i++ {
		ollama.hold <- struct{}{}
	}

	until(t, "the download ends", func() bool { return len(pullsNow(t, s).Pulls) == 0 })
}
