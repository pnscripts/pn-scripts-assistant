package server

import (
	"encoding/json"
	"net/http"

	"pn-scripts-assistant/internal/brain/config"
)

/*
 * Profiles (1.6.0): what the assistant is used for, several at once (see
 * package profiles). A choice switches groups of tools on as the switches
 * of More tools do, so it is held to the same two lists: the window's key
 * (fromTheWindowOnly) and this computer (onThisComputerOnly). No tool and
 * no setting of change_a_setting chooses a profile.
 */

func (s *Server) handleProfiles(w http.ResponseWriter, _ *http.Request) {
	ok(w, s.profilesAnswer())
}

func (s *Server) profilesAnswer() map[string]any {
	now := s.brain.ProfilesNow()

	return map[string]any{
		"chosen":    now.Chosen,
		"answered":  now.Answered,
		"catalogue": now.Catalogue,
		"groups":    s.brain.ExtrasNow(),
		"offered":   s.builtInOffered(),

		// The step of the first-run guide the setup window left it at (2
		// or 3), 0 when there is nothing to go on with (73CM, FirstRun).
		"guide_from": s.brain.Settings().FirstRunFrom,
	}
}

// handleGuideDone is the first-run guide finished or skipped after setup
// asked its first step: it does not come back.
func (s *Server) handleGuideDone(w http.ResponseWriter, _ *http.Request) {
	if _, err := s.brain.ChangeConfig(func(c *config.Config) { c.FirstRunFrom = 0 }); err != nil {
		fail(w, http.StatusInternalServerError, "that could not be saved: "+err.Error())

		return
	}

	ok(w, map[string]any{"guide_from": 0})
}

func (s *Server) handleProfilesSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Chosen []string `json:"chosen"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "that could not be read: "+err.Error())

		return
	}

	if len(body.Chosen) > 64 {
		fail(w, http.StatusBadRequest, "there are not that many profiles")

		return
	}

	if err := s.brain.SetProfiles(body.Chosen); err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	ok(w, s.profilesAnswer())
}
