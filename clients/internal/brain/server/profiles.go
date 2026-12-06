package server

import (
	"encoding/json"
	"net/http"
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
	}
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
