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
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/storage"
	"pn-scripts-assistant/internal/brain/terms"
	"pn-scripts-assistant/internal/preflight"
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

// StaysHere says that the brain cannot be kept anywhere else: a portable copy,
// or one named for this run.
func (s *Server) StaysHere() {
	s.mu.Lock()
	s.staysHere = true
	s.mu.Unlock()
}

// Why the brain is not kept in a folder that was chosen, as the page says it;
// each has its Bulgarian among the page's words.
var (
	// ErrOpenNow is a folder chosen while the assistant runs on this brain:
	// a database in use is not moved.
	ErrOpenNow = errors.New("The assistant is open, so its folder is not changed from here. Close it, then run: pn-scripts-assistant move <folder>")

	// ErrRunsThere is a chosen folder whose brain another copy of the program
	// has open now.
	ErrRunsThere = errors.New("Another copy of the assistant has the brain in that folder open. Close it first.")

	// errStaysHere is a folder chosen for a brain that is found by where the
	// program is, or by a name given to this run.
	errStaysHere = errors.New("This copy of the program keeps everything in a folder of its own, so another one cannot be chosen here.")

	// errTemporary is a folder the next start would not open a brain from.
	errTemporary = errors.New("That folder is temporary or in the trash, and the system empties it. Choose another one.")

	errInside   = errors.New("That folder is inside the one the assistant already keeps everything in. Choose one outside it.")
	errInTheWay = errors.New("That folder has files with the same names as the assistant's own. Choose an empty one.")
	errNoRoom   = errors.New("There is not enough free space for it in that folder.")
	errLeadsOut = errors.New("Something in the assistant's folder is a link to another place, so the folder cannot be moved.")
)

// inWords is a reason as the page says it; one that is not ours is left as it
// came.
func inWords(why error) error {
	for of, said := range map[error]error{
		paths.ErrNotKept:      errTemporary,
		storage.ErrIntoItself: errInside,
		storage.ErrInTheWay:   errInTheWay,
		storage.ErrNoRoom:     errNoRoom,
		storage.ErrLeadsOut:   errLeadsOut,
		ErrOpenNow:            ErrOpenNow,
		ErrRunsThere:          ErrRunsThere,
	} {
		if errors.Is(why, of) {
			return said
		}
	}

	return why
}

// AskOf is how setup asks whether the brain can be put in a folder; the one
// who moves it when setup ends answers.
func (s *Server) AskOf(can func(folder string) error) {
	s.mu.Lock()
	s.canMoveTo = can
	s.mu.Unlock()
}

// mayLiveIn is whether the brain can be put in this folder at all. Where it is
// already is always an answer.
func (s *Server) mayLiveIn(path string) error {
	if filepath.Clean(path) == filepath.Clean(s.brainFolder()) {
		return nil
	}

	s.mu.Lock()
	staysHere, beside, can := s.staysHere, s.beside, s.canMoveTo
	s.mu.Unlock()

	switch {
	case staysHere:
		return errStaysHere
	case beside:
		return ErrOpenNow
	case can != nil:
		return inWords(can(path))
	}

	return inWords(paths.NotFor(path))
}

// errOver is a press that came as setup was ending.
var errOver = errors.New("setup has ended")

// notePressed writes down what the press was for; nothing clears it. Not one
// that comes as setup ends or is closed: nothing would be left to undo it.
func (s *Server) notePressed(names []string) error {
	s.saving.Lock()
	defer s.saving.Unlock()

	s.mu.Lock()
	over := s.finished || s.closing
	s.pressedHere = s.pressedHere || !over
	s.mu.Unlock()

	if over {
		return errOver
	}

	// While Ollama is only starting, what is missing cannot be seen: it is
	// what was pressed for before.
	if len(names) == 0 {
		names = s.lastPressed
	}

	s.lastPressed = names

	return s.writeSettingsHeld(0o600, [2]string{config.DownloadPressedKey, strings.Join(names, ",")})
}

// forgetPressed clears it: everything is here, or the person paused it.
//
// Not once setup has ended, when the settings are the assistant's to write,
// nor what was pressed for in the assistant this setup stands beside.
func (s *Server) forgetPressed() {
	s.saving.Lock()
	defer s.saving.Unlock()

	if s.Finished() || !s.pressIsOurs() || len(s.pressed()) == 0 {
		return
	}

	_ = s.writeSettingsHeld(0o600, [2]string{config.DownloadPressedKey, ""})
}

// pressIsOurs is false only beside an assistant whose press it was.
func (s *Server) pressIsOurs() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return !s.beside || s.pressedHere
}

/*
 * end is setup seen through. later is "Continue without downloading": it is
 * kept, and what was pressed for before it (and failed) is let go, or the
 * assistant would go on with the download that was just declined.
 */
func (s *Server) end(later bool) error {
	s.saving.Lock()
	defer s.saving.Unlock()

	// Ended already, from another page of it: the file is the assistant's.
	if s.Finished() {
		return nil
	}

	cfg, err := config.LoadFrom(s.envPath)

	var settings [][2]string

	if err != nil || cfg.ModelLater != later {
		said := "0"
		if later {
			said = "1"
		}

		settings = append(settings, [2]string{config.ModelLaterKey, said})
	}

	// Nor for what is not needed any more: an online model was chosen since.
	if len(cfg.DownloadPressed) > 0 && (later || !s.stillNeeded()) {
		settings = append(settings, [2]string{config.DownloadPressedKey, ""})
	}

	if len(settings) > 0 {
		if err := s.writeSettingsHeld(0o600, settings...); err != nil {
			return err
		}
	}

	s.mu.Lock()
	s.finished, s.later = true, later

	// Declined while one had just begun: it stops, whatever part it is at
	// (syncWriter.Stopped).
	if later {
		s.paused = true

		if s.stop != nil {
			s.stop()
		}
	}
	s.mu.Unlock()

	return nil
}

// stillNeeded is whether setup would still download something. An Ollama that
// does not answer may lack it.
func (s *Server) stillNeeded() bool {
	need := preflight.NeedInSetup(preflight.Check(), s.paidBrain())

	return need.Silent || len(need.Pieces) > 0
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
