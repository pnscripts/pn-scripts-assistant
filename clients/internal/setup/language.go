package setup

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"pn-scripts-assistant/internal/brain/config"
)

/*
 * The language the wizard is read in, carried into the program.
 *
 * The page decides its own language (the switch on it, then the settings,
 * then the system's). What it is told here is written into the settings, so
 * the main page opens in the same language: a person who read setup in
 * Bulgarian is not handed an English program at the end of it, and the
 * other way round.
 */

// wizardLanguage is the language the settings name for the pages, or "".
func (s *Server) wizardLanguage() string {
	cfg, err := s.loadSettings()
	if err != nil {
		return ""
	}

	switch chosen := strings.ToLower(strings.TrimSpace(cfg.InterfaceLanguage)); chosen {
	case bulgarian, english:
		return chosen
	}

	// A wizard opened again on a brain whose owner speaks Bulgarian reads
	// as the main page does.
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(cfg.Language)), bulgarian) {
		return bulgarian
	}

	return ""
}

func (s *Server) saveWizardLanguage(language string) error {
	language = strings.ToLower(strings.TrimSpace(language))

	if language != bulgarian && language != english {
		return fmt.Errorf("%q is not a language of the wizard: it is bg or en", language)
	}

	return s.writeSetting(config.InterfaceLanguageSetting, language, 0o600)
}

func (s *Server) handleLanguage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Language string `json:"language"`
	}

	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil {
		s.writeJSON(w, map[string]any{"ok": false, "error": "I could not read that."})

		return
	}

	if err := s.saveWizardLanguage(body.Language); err != nil {
		s.writeJSON(w, map[string]any{"ok": false, "error": err.Error()})

		return
	}

	s.writeJSON(w, map[string]any{"ok": true, "language": strings.ToLower(strings.TrimSpace(body.Language))})
}

/*
 * languageAtTheEnd keeps the language the wizard was finished in.
 *
 * Without a press of the switch nothing was written, and the main page
 * would decide for itself: usually the same, and not when the spoken
 * language chosen two steps earlier is another one. Only a language the
 * wizard has is written, and a body that cannot be read changes nothing.
 */
func (s *Server) languageAtTheEnd(r *http.Request) {
	var body struct {
		Language string `json:"language"`
	}

	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil {
		return
	}

	_ = s.saveWizardLanguage(body.Language)
}
