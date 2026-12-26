package setup

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/terms"
)

/*
 * Nothing is downloaded before the terms are accepted and the person has
 * pressed the one button that names what it is for.
 *
 * From 1.6.0 to 2.0.5 setup's first screen started the download itself, as
 * soon as it opened: Ollama and two models, 4 to 7.5 GB, with no size said
 * and before the terms, which say the program starts no work of its own
 * until they are accepted. Now setup shows the same terms the assistant
 * does, first, and answers nothing else until they are accepted; and what
 * was pressed for is written down (config.DownloadPressed), so a download
 * cut short goes on by itself and any other waits for its press.
 */

// beforeTheTerms is what setup answers while the terms are not accepted: the
// page, what it is drawn with, and the terms.
var beforeTheTerms = map[string]bool{
	"/":            true,
	"/terms":       true,
	"/favicon.svg": true,
}

// brainFolder is the brain setup is opened for: its settings file is in it,
// and so is the record of the accepted terms.
func (s *Server) brainFolder() string { return filepath.Dir(s.envPath) }

// untilAgreed refuses everything but the terms until they are accepted.
func (s *Server) untilAgreed(next http.Handler, drawnWith ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Setup has ended and the assistant runs: a page of it that is still
		// open somewhere changes nothing any more. (It went on with what was
		// pressed for in the assistant, and Ollama came twice.)
		if s.Finished() && r.URL.Path != "/done" {
			w.WriteHeader(http.StatusGone)

			return
		}

		allowed := beforeTheTerms[r.URL.Path]

		for _, prefix := range drawnWith {
			allowed = allowed || strings.HasPrefix(r.URL.Path, prefix)
		}

		if allowed || terms.Accepted(s.brainFolder()) {
			next.ServeHTTP(w, r)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "terms": "not accepted",
			"error": "The terms of use have not been accepted yet."})
	})
}

// handleTerms shows the terms in both languages, and records them accepted.
func (s *Server) handleTerms(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, map[string]any{
			"version": terms.Version, "accepted": terms.Accepted(s.brainFolder()),
			"en": terms.In("en"), "bg": terms.In("bg"),
		})

		return
	}

	var body struct {
		Version  int    `json:"version"`
		Language string `json:"language"`
	}

	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil {
		s.writeJSON(w, map[string]any{"accepted": false, "error": "that could not be read"})

		return
	}

	_, err := terms.Accept(s.brainFolder(), body.Version, body.Language, time.Now())

	switch {
	case errors.Is(err, terms.ErrOtherVersion):
		s.writeJSON(w, map[string]any{"accepted": false, "changed": true})
	case err != nil:
		s.writeJSON(w, map[string]any{"accepted": false, "error": "The acceptance could not be saved."})
	default:
		s.writeJSON(w, map[string]any{"accepted": true})
	}
}

// pressed is what a download was pressed for and has not all arrived.
func (s *Server) pressed() []string {
	cfg, err := config.LoadFrom(s.envPath)
	if err != nil {
		return nil
	}

	return cfg.DownloadPressed
}

// Beside says that the assistant may be running on this brain already: what
// was pressed for is then its to go on with (server.GoOnDownloading), and
// setup waits for a press of its own.
func (s *Server) Beside() {
	s.mu.Lock()
	s.beside = true
	s.mu.Unlock()
}

// notePressed writes down what the press was for; nothing clears it.
func (s *Server) notePressed(names []string) error {
	return s.writeSettings(0o600, [2]string{config.DownloadPressedKey, strings.Join(names, ",")})
}

// forgetPressed clears it: everything is here, or the person paused it.
func (s *Server) forgetPressed() {
	if len(s.pressed()) > 0 {
		_ = s.notePressed(nil)
	}
}

// noteLater keeps "Continue without downloading", or that it no longer holds.
func (s *Server) noteLater(later bool) error {
	if cfg, err := config.LoadFrom(s.envPath); err == nil && cfg.ModelLater == later {
		return nil
	}

	said := "0"
	if later {
		said = "1"
	}

	return s.writeSettings(0o600, [2]string{config.ModelLaterKey, said})
}

// Later is whether setup was left with "Continue without downloading".
func (s *Server) Later() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.finished && s.later
}

// within says whether everything in some is among all.
func within(some, all []string) bool {
	have := map[string]bool{}
	for _, name := range all {
		have[name] = true
	}

	for _, name := range some {
		if !have[name] {
			return false
		}
	}

	return true
}
