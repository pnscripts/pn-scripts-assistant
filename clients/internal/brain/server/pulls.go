package server

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/brain/progress"
)

/*
 * pulls are the model downloads this server started: which are under way,
 * how far each is, which are paused and which did not finish. Before this
 * a download that failed was only written to the log, and a screen that
 * had shown it as coming had no way to learn otherwise (review of step 9);
 * and a download was a line of words with no number a bar could be drawn
 * from and no way to stop it (interface 2.0 step 12).
 *
 * A pause is the asking stopped: Ollama keeps what has arrived, whole
 * parts and the one under way, and carries on from there when the same
 * model is asked for again (models.PullCounted). So continuing is the
 * same request as starting.
 */
type pulls struct {
	mu     sync.Mutex
	byName map[string]*pull
}

// pull is one model's download.
type pull struct {
	// coming: it is being asked for now. pausing: it was told to stop and
	// has not yet. paused: it stopped because it was told to. failed: it
	// stopped by itself.
	coming, pausing, paused, failed bool

	stop context.CancelFunc

	// parts are the pieces Ollama has named so far: how much of each has
	// arrived, and how big it is.
	parts map[string][2]int64

	done, total int64

	// said is the highest percent worked out so far: what is shown does
	// not go back when Ollama names another part and the whole grows.
	said int

	// ended is closed when the asking has stopped (finished, paused or
	// failed); a new one is made each time it begins.
	ended chan struct{}

	// measured are moments with how much had arrived by then, the last
	// twenty seconds of them: the speed the time left is worked out from.
	measured []arrived
}

type arrived struct {
	at   time.Time
	done int64
}

// part notes how much of one piece has arrived.
func (p *pull) part(digest string, completed, total int64, at time.Time) {
	if p.parts == nil {
		p.parts = map[string][2]int64{}
	}

	p.parts[digest] = [2]int64{completed, total}

	var done, all int64

	for _, part := range p.parts {
		done += part[0]
		all += part[1]
	}

	p.total = all
	p.note(done, at)

	if all > 0 {
		p.said = max(p.said, int(min(done*100/all, 100)))
	}
}

// note is how much has arrived by a moment.
func (p *pull) note(done int64, at time.Time) {
	p.done = done
	p.measured = append(p.measured, arrived{at, done})

	for len(p.measured) > 2 && at.Sub(p.measured[0].at) > 20*time.Second {
		p.measured = p.measured[1:]
	}
}

// forgetSpeed starts measuring again: after a pause the old speed says
// nothing.
func (p *pull) forgetSpeed() { p.measured = nil }

/*
 * percent is how much of what Ollama has named so far has arrived, and
 * never less than was said before: Ollama names the parts of a model one
 * after the other, so the whole grows while it comes, and a number that
 * went from 100 back to 87 would say that something was lost.
 */
func (p *pull) percent() int { return p.said }

/*
 * secondsLeft is the time left at the speed measured, and whether there
 * is one to say: bytes must have arrived over at least three seconds, the
 * last of them within the last half minute. An estimate from less is a
 * number made up.
 */
func (p *pull) secondsLeft(now time.Time) (int, bool) {
	if len(p.measured) < 2 || p.total <= 0 {
		return 0, false
	}

	first, last := p.measured[0], p.measured[len(p.measured)-1]

	over := last.at.Sub(first.at)

	if over < 3*time.Second || now.Sub(last.at) > 30*time.Second || last.done <= first.done {
		return 0, false
	}

	speed := float64(last.done-first.done) / over.Seconds()

	return int(math.Ceil(float64(p.total-p.done) / speed)), true
}

// begin marks a download as under way, with how to stop it; false when it
// already is. A paused or failed one begins again with what it had.
func (p *pulls) begin(name string, stop context.CancelFunc) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.byName == nil {
		p.byName = map[string]*pull{}
	}

	one := p.byName[name]

	if one == nil {
		one = &pull{}
		p.byName[name] = one
	}

	if one.coming {
		return false
	}

	one.coming, one.pausing, one.paused, one.failed, one.stop = true, false, false, false, stop
	one.ended = make(chan struct{})
	one.forgetSpeed()

	return true
}

// landing is closed when a pause that was asked for has stopped the
// download; nil when no pause is on its way.
func (p *pulls) landing(name string) <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()

	one := p.byName[name]

	if one == nil || !one.coming || !one.pausing {
		return nil
	}

	return one.ended
}

// forget puts away a download that stopped; false when it is still
// coming, or there is none.
func (p *pulls) forget(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	one := p.byName[name]

	if one == nil || one.coming {
		return false
	}

	delete(p.byName, name)

	return true
}

// end is a download that stopped: finished, paused, or failed.
func (p *pulls) end(name string, failed bool) (paused bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	one := p.byName[name]
	if one == nil {
		return false
	}

	if one.stop != nil {
		one.stop()
	}

	paused = one.pausing

	one.coming, one.pausing, one.stop = false, false, nil
	one.forgetSpeed()

	if one.ended != nil {
		close(one.ended)
		one.ended = nil
	}

	switch {
	case paused:
		one.paused = true
	case failed:
		one.failed = true
	default:
		delete(p.byName, name)
	}

	return paused
}

// pause tells a download under way to stop and wait; false when none is.
func (p *pulls) pause(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	one := p.byName[name]

	if one == nil || !one.coming || one.pausing || one.stop == nil {
		return false
	}

	one.pausing = true
	one.stop()

	return true
}

// isPaused is a download that was paused and has stopped.
func (p *pulls) isPaused(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	one := p.byName[name]

	return one != nil && one.paused && !one.coming
}

func (p *pulls) part(name string, u models.PullUpdate) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if one := p.byName[name]; one != nil && u.Digest != "" && u.Total > 0 {
		one.part(u.Digest, u.Completed, u.Total, time.Now())
	}
}

// coming is whether a download is still being asked for, a pause that
// has not landed included.
func (p *pulls) coming(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	one := p.byName[name]

	return one != nil && one.coming
}

// state is what the Settings screen says of a model that is not here yet:
// coming, or the last download did not finish. A pause is neither.
func (p *pulls) state(name string) (coming, failed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	one := p.byName[name]
	if one == nil {
		return false, false
	}

	return one.coming && !one.pausing, one.failed
}

// PullNow is one download as a screen draws it.
type PullNow struct {
	Name    string `json:"name"`
	Percent int    `json:"percent"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`

	// SecondsLeft is there only when it was measured (pull.secondsLeft).
	SecondsLeft *int `json:"seconds_left,omitempty"`

	Paused bool `json:"paused"`
	Failed bool `json:"failed"`
}

func (p *pulls) list(now time.Time) []PullNow {
	p.mu.Lock()
	defer p.mu.Unlock()

	out := make([]PullNow, 0, len(p.byName))

	for name, one := range p.byName {
		// One of which nothing arrived and that stopped by itself never
		// began (a name Ollama does not know): there is nothing to
		// continue, and the list of models says that it did not work.
		if one.failed && one.total == 0 {
			continue
		}

		row := PullNow{
			Name: name, Percent: one.percent(), Done: one.done, Total: one.total,
			Paused: one.paused || one.pausing, Failed: one.failed,
		}

		// Whole is what Ollama says when it is done, and then the download
		// is no longer here. Until then another part may follow.
		if one.coming {
			row.Percent = min(row.Percent, 99)
		}

		if left, known := one.secondsLeft(now); known && one.coming && !one.pausing {
			row.SecondsLeft = &left
		}

		out = append(out, row)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}

// handlePulls says which models are being downloaded and how far each is.
func (s *Server) handlePulls(w http.ResponseWriter, _ *http.Request) {
	ok(w, map[string]any{"pulls": s.pulls.list(time.Now())})
}

// handleModelPull downloads a model, reporting progress as it goes. Asked
// for a model that is paused, it carries on.
func (s *Server) handleModelPull(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || body.Name == "" {
		fail(w, http.StatusBadRequest, "Which model?")

		return
	}

	// Detached from the request: a download of several gigabytes outlives any
	// sensible HTTP timeout, and the page follows it on the progress line.
	// One download of a model at a time: a second press while it comes
	// is answered as begun, and starts nothing.
	ctx, stop := context.WithCancel(context.Background())

	if !s.pulls.begin(body.Name, stop) {
		/*
		 * "Continue" pressed while the pause before it is still landing:
		 * answering "started" would start nothing and leave it paused.
		 * The pause is waited for, and then it begins again.
		 */
		landing := s.pulls.landing(body.Name)

		if landing == nil {
			stop()

			ok(w, map[string]any{"started": body.Name})

			return
		}

		select {
		case <-landing:
		case <-time.After(pauseLandsWithin):
		}

		if !s.pulls.begin(body.Name, stop) {
			stop()

			fail(w, http.StatusConflict, body.Name+" is still stopping. Press again in a moment.")

			return
		}
	}

	go func() {
		if _, err := s.pullCounted(ctx, body.Name); err != nil {
			s.log.Warn("could not pull a model", "model", body.Name, "error", err)
		}
	}()

	ok(w, map[string]any{"started": body.Name})
}

// pullCounted downloads a model that was begun (pulls.begin), counting what
// arrives, and says how it ended. A pause is not an error.
func (s *Server) pullCounted(ctx context.Context, name string) (paused bool, err error) {
	defer progress.Done()

	client := s.pullClient()

	// Nothing here to answer with yet: the first model that can is used from
	// the next question on.
	first := !models.Embeds(name) && !client.CanAnswer(ctx)

	err = client.PullCounted(ctx, name, func(u models.PullUpdate) {
		s.pulls.part(name, u)

		if u.Total > 0 && u.Completed > 0 {
			progress.Set("model", fmt.Sprintf("Downloading %s: %s of %s",
				name, models.ReadableSize(u.Completed), models.ReadableSize(u.Total)))

			return
		}

		progress.Set("model", fmt.Sprintf("%s: %s", name, u.Status))
	})

	// Kept, so the Settings screen can say a download did not finish
	// instead of showing it as coming for good. A pause is not that.
	if s.pulls.end(name, err != nil) {
		return true, nil
	}

	if err == nil && first {
		s.brain.ModelArrived(name)
	}

	return false, err
}

// pauseLandsWithin is how long "continue" waits for a pause to land.
const pauseLandsWithin = 5 * time.Second

// handleModelPullForget puts away the card of a download that stopped.
// What has arrived stays with Ollama: asked for again, it carries on.
func (s *Server) handleModelPullForget(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || body.Name == "" {
		fail(w, http.StatusBadRequest, "Which model?")

		return
	}

	if !s.pulls.forget(body.Name) {
		fail(w, http.StatusBadRequest, body.Name+" is being downloaded, or was not.")

		return
	}

	s.declined(body.Name)

	ok(w, map[string]any{"forgotten": body.Name})
}

// handleModelPullPause stops a download until it is asked for again.
func (s *Server) handleModelPullPause(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || body.Name == "" {
		fail(w, http.StatusBadRequest, "Which model?")

		return
	}

	if !s.pulls.pause(body.Name) {
		fail(w, http.StatusBadRequest, body.Name+" is not being downloaded.")

		return
	}

	s.declined(body.Name)

	ok(w, map[string]any{"paused": body.Name})
}
