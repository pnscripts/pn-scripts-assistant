package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"pn-scripts-assistant/internal/brain/mcp"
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
 *
 * A client the person made by hand with the server's sign-in service
 * (pre-registration) is given with client and taken back with client-off;
 * its secret is never sent back.
 *
 * A page of the server's own that it waits to have opened (URL-mode
 * elicitation) goes through the same card: page (its address, host and
 * reason), visit (the person said yes to the address the card showed),
 * decline.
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
	case "client":
		var body struct {
			ClientID string `json:"client_id"`
			Secret   string `json:"client_secret"`
			Host     string `json:"host"`
			Port     int    `json:"port"`
		}

		if !decode(w, r, &body) {
			return
		}

		err := g.SetClient(id, mcpauth.Preset{ClientID: strings.TrimSpace(body.ClientID), Secret: strings.TrimSpace(body.Secret),
			Host: body.Host, Port: body.Port})
		if err != nil {
			why := ""

			switch {
			case errors.Is(err, mcpauth.ErrPreset):
				why = "preset"
			case errors.Is(err, mcp.ErrNotSealed):
				why = "sealed"
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error(), "refusal": why})

			return
		}

		ok(w, map[string]any{"integrations": g.List()})
	case "client-off":
		if err := g.DropClient(id); err != nil {
			fail(w, http.StatusBadRequest, err.Error())

			return
		}

		ok(w, map[string]any{"integrations": g.List()})
	case "page":
		ask, waiting := g.PageAsked(id)
		if !waiting {
			fail(w, http.StatusNotFound, "no page waits to be opened")

			return
		}

		ok(w, map[string]any{"page": ask})
	case "visit":
		var body struct {
			Address string `json:"address"`
		}

		if r.ContentLength > 0 && !decode(w, r, &body) {
			return
		}

		if err := g.OpenPage(id, body.Address); err != nil {
			// The page names why in its own words: the browser, or a card that changed.
			why := "gone"
			if errors.Is(err, mcp.ErrNoBrowser) {
				why = "browser"
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error(), "refusal": why})

			return
		}

		ok(w, map[string]any{"integrations": g.List()})
	case "decline":
		g.DeclinePage(id)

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
