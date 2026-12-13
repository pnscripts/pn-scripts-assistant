package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"pn-scripts-assistant/internal/brain/pro"
)

/*
 * PN Scripts Assistant Pro (package pro, ADR 0010; assets/js/pro.js): the
 * card under Settings that says whether Pro is active, opens the Freemius
 * checkout in the person's own browser, and takes, checks and removes a
 * licence key.
 *
 * Reading the card is open to whoever may read Settings: it shows the end of
 * a key, never the key. Everything that changes it is the window's (a post
 * needs the window's key, fromTheWindowOnly) and this computer's (nothing
 * away from it may post here, madeAtThisComputerOnly): a licence is given to
 * the computer it is typed at. Opening the checkout opens a browser on this
 * computer, so a device elsewhere opens the link in its own instead.
 */

// proView is the card.
type proView struct {
	pro.Status

	// Buy is the checkout link for each way to pay, in the order offered.
	Buy []proLink `json:"buy"`

	// Account is where a buyer manages the licence, invoices and refunds.
	Account string `json:"account"`

	// Unlocks is everything Pro unlocks, whether or not it is active.
	Unlocks []pro.Feature `json:"unlocks"`

	// Here is whether the page is at this computer, where the key is typed.
	Here bool `json:"here"`
}

type proLink struct {
	Cycle pro.Cycle `json:"cycle"`
	Link  string    `json:"link"`
}

func (s *Server) proView(r *http.Request, st pro.Status) proView {
	v := proView{Status: st, Account: pro.AccountLink(), Unlocks: pro.Features(), Here: s.whoIsAsking(r).Here}

	for _, c := range pro.Cycles() {
		v.Buy = append(v.Buy, proLink{Cycle: c, Link: pro.CheckoutLink(c)})
	}

	return v
}

func (s *Server) handlePro(w http.ResponseWriter, r *http.Request) {
	ok(w, s.proView(r, s.brain.Pro.Status()))
}

// handleProOpen opens the checkout for a way to pay, or the account page,
// in this computer's own browser. Only those fixed addresses: nothing the
// page sends becomes an address.
func (s *Server) handleProOpen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		What string `json:"what"`
	}

	if !decodeUpTo(w, r, &body, 1<<10) {
		return
	}

	where := pro.CheckoutLink(pro.Cycle(body.What))
	if body.What == "account" {
		where = pro.AccountLink()
	}

	if where == "" {
		failWith(w, http.StatusBadRequest, "there is no such page", "what")

		return
	}

	if err := openOutside(where); err != nil {
		failWith(w, http.StatusInternalServerError, "the browser could not be opened: "+err.Error(), "browser")

		return
	}

	ok(w, map[string]string{"opened": where})
}

// proFailed says why a licence step did not happen, with a word the page
// says in its own language.
func (s *Server) proFailed(w http.ResponseWriter, r *http.Request, st pro.Status, err error) {
	status, why := http.StatusBadGateway, "offline"

	if refusal, isNo := pro.IsRefusal(err); isNo {
		status, why = http.StatusConflict, refusal.Why
	}

	switch {
	case errors.Is(err, pro.ErrHasKey):
		status, why = http.StatusConflict, "hasKey"
	case errors.Is(err, pro.ErrNoKey):
		status, why = http.StatusConflict, "noKey"
	case errors.Is(err, context.DeadlineExceeded):
		status, why = http.StatusGatewayTimeout, "offline"
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "why": why, "pro": s.proView(r, st)})
}

// proWait is how long a licence step may take: Freemius answers in well
// under a second, and a step that hangs must still end.
const proWait = 30 * time.Second

func (s *Server) handleProActivate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}

	if !decodeUpTo(w, r, &body, 1<<10) {
		return
	}

	if _, err := pro.CleanKey(body.Key); err != nil {
		failWith(w, http.StatusBadRequest, err.Error(), "format")

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), proWait)
	defer cancel()

	st, err := s.brain.Pro.Activate(ctx, body.Key)
	if err != nil {
		s.proFailed(w, r, st, err)

		return
	}

	s.brain.Log.Info("PN Scripts Assistant Pro was activated on this computer", "plan", st.Plan, "test", st.Test)
	ok(w, s.proView(r, st))
}

func (s *Server) handleProCheck(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), proWait)
	defer cancel()

	st, err := s.brain.Pro.Check(ctx)
	if err != nil {
		s.proFailed(w, r, st, err)

		return
	}

	ok(w, s.proView(r, st))
}

// handleProRemove frees this computer's place on the key and removes it.
// Without the internet the key stays unless "forget" says to remove it here
// anyway; its place is then freed in the Freemius account.
func (s *Server) handleProRemove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Forget bool `json:"forget"`
	}

	if !decodeUpTo(w, r, &body, 1<<10) {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), proWait)
	defer cancel()

	st, err := s.brain.Pro.Deactivate(ctx, body.Forget)
	if err != nil && (st.State != pro.Free || !body.Forget) {
		s.proFailed(w, r, st, err)

		return
	}

	s.brain.Log.Info("the Pro licence was removed from this computer", "freed", err == nil)
	ok(w, struct {
		proView
		Freed bool `json:"freed"` // whether its place on the key was freed too
	}{s.proView(r, st), err == nil})
}
