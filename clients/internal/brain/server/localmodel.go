package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/preflight"
)

/*
 * The models this computer still needs, and the one button that fetches them.
 *
 * The same question setup's first screen asks (setup/press.go), for somebody
 * who answered "Continue without downloading", or whose model has gone since:
 * what is missing, what it costs, and one press. Shown in Settings, and over
 * the conversation while there is no model to answer.
 *
 * Nothing here starts by itself. Until 2.0.5 every start of the program
 * fetched a missing model without asking; now a start goes on only with what
 * was pressed for and cut short (config.DownloadPressed).
 */

// localFetch is the download under way, or how the last one ended.
type localFetch struct {
	mu sync.Mutex

	running bool
	now     string // the piece under way
	percent int    // of it; -1 when it does not say
	none    bool   // when last looked at, nothing here could answer

	looking sync.WaitGroup // the look a start takes (GoOnDownloading)
	failed  string         // why the last one stopped, if it did
}

// LocalModel is what the button is drawn from.
type LocalModel struct {
	preflight.Need

	// CannotAnswer: nothing here or online answers until it is downloaded.
	CannotAnswer bool `json:"cannot_answer"`

	Running bool   `json:"running"`
	Now     string `json:"now,omitempty"`
	Percent int    `json:"percent"`
	Failed  string `json:"failed,omitempty"`
}

// localNeed is preflight.LocalNeed, and installOllamaHere its install; both
// variables so a test can stand in for this computer.
var (
	localNeed = preflight.LocalNeed

	installOllamaHere = func(ctx context.Context, w *percentWriter) error {
		for _, req := range preflight.Requirements() {
			if req.Name == "Ollama" {
				return preflight.InstallContext(ctx, req, w)
			}
		}

		return errors.New("Ollama cannot be installed from here")
	}
)

// needNow is what is missing as the settings stand: a key that privacy keeps
// from answering answers nothing.
func (s *Server) needNow() preflight.Need {
	cfg := s.brain.Settings()

	return localNeed(cfg.PaidProviderUsable(), cfg.OllamaURL)
}

func (s *Server) handleLocalModel(w http.ResponseWriter, _ *http.Request) {
	ok(w, s.localModelNow())
}

func (s *Server) localModelNow() LocalModel {
	out := LocalModel{Need: s.needNow(), Percent: -1}

	for _, p := range out.Pieces {
		out.CannotAnswer = out.CannotAnswer || p.What == preflight.PieceAnswers
	}

	// Nor does anything while Ollama is silent.
	out.CannotAnswer = out.CannotAnswer || (out.Silent && !s.brain.Settings().PaidProviderUsable())

	s.local.mu.Lock()

	// One came that this program did not download itself: setup opened
	// beside it did, or a terminal.
	came := s.local.none && !out.CannotAnswer && !s.local.running

	if !out.Silent {
		s.local.none = out.CannotAnswer
	}

	out.Running, out.Now, out.Percent, out.Failed = s.local.running, s.local.now, s.local.percent, s.local.failed
	s.local.mu.Unlock()

	if came {
		s.modelCame()
	}

	return out
}

// modelCame settles which model answers, as a start does, without one.
func (s *Server) modelCame() {
	cfg := s.brain.Settings()

	name, err := models.Here(context.Background(), models.New(cfg.OllamaURL), cfg.OllamaModel)
	if err != nil || name == "" {
		return
	}

	s.brain.ModelArrived(name)
}

// handleGetLocalModel is the press.
func (s *Server) handleGetLocalModel(w http.ResponseWriter, _ *http.Request) {
	need := s.needNow()

	if need.Silent {
		fail(w, http.StatusConflict, "Ollama is installed but does not answer, so what is missing cannot be seen. Close the assistant and open it again.")

		return
	}

	if len(need.Pieces) == 0 {
		ok(w, s.localModelNow())

		return
	}

	if !need.Enough {
		fail(w, http.StatusConflict, "There is not enough free space on the disk.")

		return
	}

	// Written down first: a computer switched off half way goes on with it.
	if _, err := s.brain.ChangeConfig(func(c *config.Config) { c.DownloadPressed = need.Names() }); err != nil {
		fail(w, http.StatusInternalServerError, "That could not be saved, so nothing was started.")

		return
	}

	s.fetchLocalModel(need.Names())

	ok(w, s.localModelNow())
}

// GoOnDownloading goes on with what was pressed for and cut short by the
// program or the computer stopping, and downloads nothing otherwise. A model
// left for later that has come since is no longer missing: setup may open by
// itself again the day it goes.
func (s *Server) GoOnDownloading(context.Context) {
	cfg := s.brain.Settings()

	if len(cfg.DownloadPressed) > 0 {
		s.fetchLocalModel(cfg.DownloadPressed)

		return
	}

	if !cfg.ModelLater {
		return
	}

	s.local.looking.Add(1)

	go func() {
		defer s.local.looking.Done()

		if now := s.needNow(); now.Silent || len(now.Pieces) > 0 {
			return
		}

		if _, err := s.brain.ChangeConfig(func(c *config.Config) { c.ModelLater = false }); err != nil {
			s.log.Warn("could not record that the model is here now", "error", err)
		}
	}()
}

// fetchLocalModel downloads what is missing among these names, in the
// background. One at a time: a second press while it runs changes nothing.
func (s *Server) fetchLocalModel(names []string) {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()

	if s.local.running {
		return
	}

	s.local.running, s.local.failed = true, ""

	go func() {
		stopped, err := s.fetchPieces(names)
		if err != nil {
			s.log.Warn("the download for this computer did not finish", "error", err)
		}

		// Done, or paused by the person: nothing goes on by itself. One that
		// failed is tried again at the next start, as it was pressed for.
		if stopped || err == nil {
			now := s.needNow()
			missing := now.Silent || len(now.Pieces) > 0

			if _, err := s.brain.ChangeConfig(func(c *config.Config) {
				c.DownloadPressed = nil
				c.ModelLater = c.ModelLater && missing
			}); err != nil {
				s.log.Warn("could not record that the download ended", "error", err)
			}
		}

		s.local.mu.Lock()
		defer s.local.mu.Unlock()

		s.local.running, s.local.now, s.local.percent = false, "", -1

		// The one that answers was settled as it came (Brain.ModelArrived).
		s.local.none = s.local.none && (stopped || err != nil)

		if err != nil {
			s.local.failed = err.Error()
		}
	}()
}

// pullLookedAtEvery is how often a download begun elsewhere is looked at.
const pullLookedAtEvery = 200 * time.Millisecond

// ollamaStartsWithin is how many seconds Ollama is waited for.
const ollamaStartsWithin = 90

func (s *Server) nowFetching(name string) {
	s.local.mu.Lock()
	s.local.now, s.local.percent = name, -1
	s.local.mu.Unlock()
}

// fetchPieces fetches them in the order they are needed; stopped is a pause.
func (s *Server) fetchPieces(names []string) (stopped bool, err error) {
	ctx := context.Background()

	need := s.needNow()

	// At a start, Ollama may still be starting too.
	for tries := 0; need.Silent; tries++ {
		if tries == ollamaStartsWithin {
			return false, errors.New("Ollama does not answer")
		}

		time.Sleep(time.Second)

		need = s.needNow()
	}

	// Also when nobody is there to read it: the card says what is missing.
	if !need.Enough {
		return false, errors.New("there is not enough free space on the disk")
	}

	for _, p := range need.Pieces {
		if !slices.Contains(names, p.Name) {
			continue
		}

		s.nowFetching(p.Name)

		if p.What == preflight.PieceRuns {
			if err := installOllamaHere(ctx, &percentWriter{s: s}); err != nil {
				return false, err
			}

			continue
		}

		if paused, err := s.pullOne(p.Name); paused || err != nil {
			return paused, err
		}
	}

	return false, nil
}

// pullOne downloads a model and waits for it, with the card of downloads.js.
func (s *Server) pullOne(name string) (paused bool, err error) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	// Being downloaded already, from its card in Settings: waited for, and
	// a pause of it is a pause of this.
	for !s.pulls.begin(name, stop) {
		time.Sleep(pullLookedAtEvery)

		if s.pulls.isPaused(name) {
			return true, nil
		}
	}

	return s.pullCounted(ctx, name)
}

// percentWriter reads how far a download is off what its installer says
// ("112MB of 1.3GB").
type percentWriter struct{ s *Server }

var saidOf = regexp.MustCompile(`([\d.]+)\s*([KMG])i?B\s+of\s+([\d.]+)\s*([KMG])i?B`)

func (w *percentWriter) Write(line []byte) (int, error) {
	if m := saidOf.FindSubmatch(line); m != nil {
		unit := map[string]float64{"K": 1, "M": 1 << 10, "G": 1 << 20}
		done, _ := strconv.ParseFloat(string(m[1]), 64)
		total, _ := strconv.ParseFloat(string(m[3]), 64)

		if total > 0 {
			w.s.local.mu.Lock()
			w.s.local.percent = min(100, int(100*done*unit[string(m[2])]/(total*unit[string(m[4])])))
			w.s.local.mu.Unlock()
		}
	}

	return len(line), nil
}

// pullClient is Ollama as the settings name it now.
func (s *Server) pullClient() *models.Client { return models.New(s.brain.Settings().OllamaURL) }
