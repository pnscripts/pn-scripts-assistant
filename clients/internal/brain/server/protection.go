package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/protect"
)

/*
 * What the brain stops and asks about, and what it has learned.
 *
 * Reachable from the interface and from setup, and from nowhere else. There is
 * deliberately no tool for any of this: a page the brain reads could otherwise
 * ask it to switch off the rule protecting the keys and then read them, which
 * is the entire attack this exists to interrupt.
 *
 * That is also why it is safe for approving a file to be remembered
 * automatically. The remembering is visible here and any of it can be taken
 * back, and nothing but a person can put anything into it.
 */
func (s *Server) handleProtection(w http.ResponseWriter, r *http.Request) {
	chosen := protect.InForce()

	rules := make([]map[string]any, 0, len(protect.BuiltIn))

	for _, rule := range protect.BuiltIn {
		rules = append(rules, map[string]any{
			"id":    rule.ID,
			"what":  rule.What,
			"why":   rule.Why,
			"fixed": rule.Fixed,
			"on":    rule.Fixed || protect.On(rule.ID),
		})
	}

	ok(w, map[string]any{
		"rules": rules,
		"yours": chosen.Extra,
		// What it has been told is fine, which is the half that grows by
		// itself and therefore the half worth being able to see.
		"learned": chosen.Allowed,
	})
}

func (s *Server) handleSetProtection(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// Each is optional; only what is sent is changed, so the panel can
		// send one toggle without having to restate the whole list.
		Off     *[]string `json:"off"`
		Yours   *[]string `json:"yours"`
		Learned *[]string `json:"learned"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "could not read that request")

		return
	}

	/*
	 * From a device elsewhere only what tightens (ADR 0009, decision 10):
	 * a rule switched back on, a path of its person's added, an exception
	 * taken back. A rule switched off, a path taken out or a file told to
	 * be fine lets more run with nobody asked, and is the window's. The
	 * whole post is refused, so nothing of it is half saved.
	 *
	 * Looked at and written under one lock (protect.Change, decision 11):
	 * judged against one look and saved after the window's own save, a
	 * device's post put back the exception the window had just taken away.
	 */
	window := s.mayWiden(r)

	chosen, err := protect.Change(s.brain.Root, func(now protect.Choices) (protect.Choices, error) {
		next := now

		if body.Off != nil {
			next.Off = *body.Off
		}

		if body.Yours != nil {
			next.Extra = *body.Yours
		}

		if body.Learned != nil {
			next.Allowed = *body.Learned
		}

		if !window && loosens(now, next) {
			return now, brain.ErrWidensFreedom
		}

		return next, nil
	})
	if errors.Is(err, brain.ErrWidensFreedom) {
		s.windowWidens(w, r)

		return
	}

	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	s.log.Info("what the brain asks about was changed",
		"switched off", len(chosen.Off), "yours", len(chosen.Extra), "allowed", len(chosen.Allowed))

	s.handleProtection(w, r)
}

// loosens is whether the protection after a change asks about less than
// before: a rule more is off, a path of the person's is gone, or a file
// more is told to be fine.
func loosens(before, after protect.Choices) bool {
	return adds(before.Off, after.Off) || adds(after.Extra, before.Extra) || adds(before.Allowed, after.Allowed)
}

// adds is whether the second list holds something the first does not.
func adds(first, second []string) bool {
	have := make(map[string]bool, len(first))
	for _, v := range first {
		have[strings.TrimSpace(v)] = true
	}

	for _, v := range second {
		if v = strings.TrimSpace(v); v != "" && !have[v] {
			return true
		}
	}

	return false
}
