package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"pn-scripts-assistant/internal/brain/config"
	"strings"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * What the brain is allowed to do on this machine.
 *
 * A separate page from Privacy because they are separate questions, and
 * putting them together is what made the only way to let the brain do more be
 * to let more leave. Privacy is what may reach somebody else's computer; this
 * is what may happen on yours.
 */

// handlePermissions lists every capability, what it does, and what has been
// decided about it.
//
// Every capability, not only the ones with a decision: a permissions page that
// shows what you have already agreed to answers the wrong question. The one
// somebody has is "what can this thing do", and that list has to be complete
// or it is reassurance rather than information.
func (s *Server) handlePermissions(w http.ResponseWriter, r *http.Request) {
	granted := map[string]permits.Grant{}

	if s.brain.Permits != nil {
		for _, g := range s.brain.Permits.List() {
			granted[g.Tool] = g
		}
	}

	forThisRun := map[string]bool{}

	if s.brain.Permits != nil {
		for _, name := range s.brain.Permits.OnlyForThisRun() {
			forThisRun[name] = true
		}
	}

	type capability struct {
		Name string `json:"name"`
		What string `json:"what"`

		// NameBG is what a skill calls itself in Bulgarian (the heading of
		// its Bulgarian text). A tool's name in both languages is the
		// page's own (i18n.js TOOLS).
		NameBG string `json:"name_bg,omitempty"`

		// Plain is the same in a sentence for a person, in both languages.
		// See tools.Plain.
		PlainEN  string `json:"what_en,omitempty"`
		PlainBG  string `json:"what_bg,omitempty"`
		Changes  bool   `json:"changes_something"`
		Decision string `json:"decision"`
		Why      string `json:"why,omitempty"`
		ThisRun  bool   `json:"only_this_run,omitempty"`

		/*
		 * Hidden is a capability that is out of reach, and why.
		 *
		 * Shown greyed rather than omitted, because "why can it not do that"
		 * has several different answers and somebody deserves to know which
		 * one they are looking at. It used to have one — privacy — and the
		 * field said so in its name; now it can also be something its owner
		 * switched off, or something whose engine is not installed, so the
		 * reason travels with it rather than being assumed by whoever reads
		 * the field.
		 */
		Hidden bool   `json:"hidden,omitempty"`
		Why2   string `json:"hidden_why,omitempty"`

		// HiddenBy is the reason as a word the page can put in either
		// language: off, needs or privacy.
		HiddenBy string `json:"hidden_by,omitempty"`

		// Off is its owner's own switch, which the Control page throws.
		Off bool `json:"off"`

		// Leaves is whether using it can send anything off this machine,
		// and what. See tools.Leaves.
		Leaves     bool   `json:"leaves"`
		LeavesWhat string `json:"leaves_what,omitempty"`
	}

	out := []capability{}

	// What can run, under the name it runs by: a standing permission is
	// for a part (put_in_the_diary), never for a merged tool.
	for _, t := range s.brain.Agent.Registry.Callable() {
		c := capability{
			Name:     t.Name(),
			What:     t.Description(),
			PlainEN:  tools.PlainOf(t, "en"),
			PlainBG:  tools.PlainOf(t, "bg"),
			Changes:  t.Risk() == tools.Mutating,
			Decision: string(permits.Ask),
			ThisRun:  forThisRun[t.Name()],
		}

		if named, ok := t.(interface{ NameBG() string }); ok {
			c.NameBG = named.NameBG()
		}

		// The standing decision, as recorded. While everything is allowed
		// nothing asks whatever this says; see everything_allowed below.
		if !c.Changes {
			c.Decision = string(permits.Allow)
		}

		if g, ok := granted[t.Name()]; ok {
			c.Decision = string(g.Answer)
			c.Why = g.Why
		}

		if s.brain.Agent.OffLimits != nil && s.brain.Agent.OffLimits(t.Name()) {
			c.Hidden, c.Why2 = true, s.whyHidden(t.Name())
			c.HiddenBy = s.hiddenBy(t.Name())
		}

		c.Off = s.switchedOff(t.Name())
		c.Leaves, c.LeavesWhat = tools.Leaves(t)

		out = append(out, c)
	}

	inForce, byOffice := s.brain.PrivacyInForce()

	ok(w, map[string]any{
		"freedom": string(s.brain.Freedom()),
		"privacy": s.brain.Cfg.Privacy,

		// The mode in force, and whether the office is why (2.0.0).
		"privacy_in_force":  inForce,
		"privacy_by_office": byOffice,

		// Its own switch, on this page, because it is a permission and not a
		// privacy setting: it asks public servers questions that contain
		// nothing of the owner's.
		"look_online":  s.brain.Cfg.LookOnline,
		"capabilities": out,

		// Every limit lifted (ADR 0007), and whether its owner put them back
		// with BRAIN_CONFINE.
		"everything_allowed": s.brain.Unbounded(),

		// Whether answers say where they came from, by number.
		"cite_sources": s.brain.Cfg.CiteSources,
		"confine":      s.brain.Cfg.Confine,

		// An upgrade moved this brain from acting freely to asking, and
		// the window has yet to say so (ADR 0009).
		"asking_changed": s.brain.AskingChanged(),

		// Read on a device elsewhere, which only narrows (decision 10):
		// the page then offers no yes and no setting that asks less.
		"narrow_only": !s.whoIsAsking(r).Here,
	})
}

/*
 * handleDecide records a standing decision about one capability.
 *
 * From this page only, never from a conversation. A model that can widen its
 * own permissions by being asked to has no permissions at all: anything that
 * can talk to it — including a web page it was told to read — can ask.
 */
func (s *Server) handleDecide(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tool   string `json:"tool"`
		Answer string `json:"answer"`
		Why    string `json:"why"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "I could not read that.")

		return
	}

	if s.brain.Permits == nil {
		fail(w, http.StatusInternalServerError, "There is nowhere to record that.")

		return
	}

	tool := strings.TrimSpace(body.Tool)

	if tool == "" {
		fail(w, http.StatusBadRequest, "Which capability?")

		return
	}

	/*
	 * From a device elsewhere, whatever its rights, only what narrows
	 * (ADR 0009, decision 10; the owner's „Само от прозореца“ of
	 * 07.12.2026): a never, or a yes taken back to asking. A standing yes,
	 * and asking again about what is refused, are given in the window. A
	 * program on this computer without the key never got this far (guard).
	 */
	if !s.whoIsAsking(r).Here {
		err := s.brain.Permits.Narrow(tool, permits.Answer(strings.TrimSpace(body.Answer)), body.Why)

		switch {
		case errors.Is(err, permits.ErrWidens):
			s.windowWidens(w, r)
		case err != nil:
			fail(w, http.StatusBadRequest, err.Error())
		default:
			s.brain.Log.Info("permission narrowed from a device", "tool", tool, "answer", body.Answer)

			ok(w, map[string]any{"tool": tool, "answer": body.Answer})
		}

		return
	}

	switch permits.Answer(strings.TrimSpace(body.Answer)) {
	case permits.Allow:
		if err := s.brain.Permits.Remember(tool, permits.Allow, body.Why); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())

			return
		}

	case permits.Refuse:
		if err := s.brain.Permits.Remember(tool, permits.Refuse, body.Why); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())

			return
		}

	case permits.Ask:
		// Back to asking, which is what removing a decision means.
		if err := s.brain.Permits.Forget(tool); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())

			return
		}

	default:
		fail(w, http.StatusBadRequest, "That is allow, refuse or ask.")

		return
	}

	s.brain.Log.Info("permission changed", "tool", tool, "answer", body.Answer)

	ok(w, map[string]any{"tool": tool, "answer": body.Answer})
}

/*
 * handleLookOnline switches looking things up on or off.
 *
 * Separate from privacy on purpose and deliberately not part of it. Privacy is
 * where your words go; this is whether the program may ask a public server
 * whether a newer version exists. They were one setting, so keeping a
 * conversation on this machine also meant never being told an update existed —
 * and nobody makes that second decision on purpose.
 */
func (s *Server) handleLookOnline(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On bool `json:"on"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "I could not read that.")

		return
	}

	// Switching it on lets the program ask public servers unasked: from
	// the window only. Off, or on while it is on, is a device's too.
	window := s.whoIsAsking(r).Here

	_, err := s.brain.ChangeConfigChecked(func(cfg *config.Config) error {
		if !window && body.On && !cfg.LookOnline {
			return brain.ErrWidensFreedom
		}

		cfg.LookOnline = body.On

		return nil
	})
	if errors.Is(err, brain.ErrWidensFreedom) {
		s.windowWidens(w, r)

		return
	}

	if err != nil {
		fail(w, http.StatusInternalServerError, "I could not write it down: "+err.Error())

		return
	}

	s.brain.Log.Info("looking things up online changed", "on", body.On)

	ok(w, map[string]any{"look_online": body.On})
}

// handleFreedom changes how much may be done without asking each time.
func (s *Server) handleFreedom(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Level string `json:"level"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "I could not read that.")

		return
	}

	// A device elsewhere makes it ask more, never less (decision 10).
	use := s.brain.UseFreedom
	if !s.whoIsAsking(r).Here {
		use = s.brain.UseFreedomNoWider
	}

	level, err := use(body.Level)
	if errors.Is(err, brain.ErrWidensFreedom) {
		s.windowWidens(w, r)

		return
	}

	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	ok(w, map[string]any{"freedom": string(level), "means": permits.Means(level)})
}

/*
 * handleAskingNotice ends the one-time notice that an upgrade made this
 * brain ask (ADR 0009). It changes nothing else: going back to acting
 * freely is the freedom select, chosen on purpose.
 */
func (s *Server) handleAskingNotice(w http.ResponseWriter, r *http.Request) {
	if err := s.brain.AskingNoticeSeen(); err != nil {
		fail(w, http.StatusInternalServerError, "That could not be written down: "+err.Error())

		return
	}

	ok(w, map[string]any{"asking_changed": false})
}

// switchedOff is whether its owner switched this one tool off by name.
func (s *Server) switchedOff(tool string) bool {
	for _, id := range s.brain.Cfg.TurnedOff {
		if strings.EqualFold(strings.TrimSpace(id), tool) ||
			strings.EqualFold(strings.TrimSpace(id), "tool:"+tool) {
			return true
		}
	}

	return false
}

// hiddenBy is whyHidden as one word, for a page that says it in its own
// language.
func (s *Server) hiddenBy(tool string) string {
	switch why := s.whyHidden(tool); {
	case strings.HasPrefix(why, "switched off"):
		return "off"
	case strings.Contains(why, "is switched off"):
		return "needs"
	default:
		return "privacy"
	}
}

/*
 * whyHidden is the reason a capability is out of reach, in words.
 *
 * Three reasons and they are not alike: a privacy setting that its owner can
 * change in a moment, a decision they made about this machine, and something
 * that is not installed. Telling somebody the wrong one sends them to the
 * wrong panel.
 */
func (s *Server) whyHidden(tool string) string {
	for _, id := range s.brain.Cfg.TurnedOff {
		if strings.EqualFold(strings.TrimSpace(id), tool) ||
			strings.EqualFold(strings.TrimSpace(id), "tool:"+tool) {
			return "switched off in What is on this machine"
		}
	}

	if s.brain.Agent != nil && s.brain.Agent.Registry != nil {
		for _, needed := range s.brain.Agent.Registry.Needing(tool) {
			for _, id := range s.brain.Cfg.TurnedOff {
				if strings.EqualFold(strings.TrimSpace(id), needed) {
					return needed + " is switched off in What is on this machine"
				}
			}
		}
	}

	return "out of reach at this privacy setting"
}
