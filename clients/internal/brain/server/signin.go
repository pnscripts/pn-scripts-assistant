package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"pn-scripts-assistant/internal/brain/mcpauth"
)

/*
 * handleSignIn is the card's side of signing in to an integration
 * elsewhere: begin (the address comes back for the card to show), show
 * (the address again, after a reload), open (the person said yes: the
 * address goes to their browser), cancel (the sign-in under way only), out
 * (the grant too). All of /api/signin/ is the window's: the address carries
 * the sign-in's state, and the list everyone may read only says that one is
 * under way.
 */
func (s *Server) handleSignIn(w http.ResponseWriter, r *http.Request) {
	g := s.brain.Integrations

	if g == nil {
		fail(w, http.StatusNotFound, "this build has no integrations")

		return
	}

	id := strings.TrimSpace(r.PathValue("id"))

	switch r.PathValue("action") {
	case "begin":
		address, err := g.BeginSignIn(r.Context(), id)
		if err != nil {
			signInFailed(w, err)

			return
		}

		ok(w, map[string]any{"address": address, "integrations": g.List()})
	case "show":
		address, under := g.SignInAddress(id)
		if !under {
			fail(w, http.StatusNotFound, "no sign-in is under way")

			return
		}

		ok(w, map[string]any{"address": address})
	case "cancel":
		g.CancelSignIn(id)

		ok(w, map[string]any{"integrations": g.List()})
	case "open":
		var body struct {
			Address string `json:"address"`
		}

		if r.ContentLength > 0 && !decode(w, r, &body) {
			return
		}

		if err := g.OpenSignIn(id, body.Address); err != nil {
			fail(w, http.StatusBadRequest, err.Error())

			return
		}

		ok(w, map[string]any{"integrations": g.List()})
	case "out":
		if err := g.SignOut(r.Context(), id); err != nil {
			fail(w, http.StatusBadRequest, err.Error())

			return
		}

		ok(w, map[string]any{"integrations": g.List()})
	default:
		fail(w, http.StatusNotFound, "there is no such action")
	}
}

// signInFailed says why, with the refusal's key for the page's words.
func signInFailed(w http.ResponseWriter, err error) {
	var r *mcpauth.Refusal
	if errors.As(err, &r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error(), "refusal": r.Key})

		return
	}

	fail(w, http.StatusBadRequest, err.Error())
}
