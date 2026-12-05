package server

import (
	"encoding/json"
	"net/http"

	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * More tools, and how often each tool is used (1.5.0).
 *
 * Two small things on two pages. Settings shows the groups of tools that
 * are off until asked for, each with a switch; the switch is the window's
 * own (fromTheWindowOnly) and this computer's (onThisComputerOnly), because
 * it decides whether the assistant may click, type, drive a signed-in
 * browser or ask for root, and neither another program nor a device
 * elsewhere decides that. Upkeep shows the count of calls by tool name,
 * kept on this computer and sent nowhere, with a button that empties it.
 */

func (s *Server) handleExtras(w http.ResponseWriter, _ *http.Request) {
	ok(w, map[string]any{"groups": s.brain.ExtrasNow(), "offered": s.builtInOffered()})
}

// builtInOffered is how many of the program's own tools the model is offered
// now. Skills and the tools of integrations are their owner's and are
// offered only when a request matches them, so they are not in this number.
func (s *Server) builtInOffered() int {
	n := 0

	for _, t := range s.brain.Agent.Registry.All() {
		if _, added := t.(tools.Replaceable); !added {
			n++
		}
	}

	return n
}

func (s *Server) handleExtraSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "that could not be read: "+err.Error())

		return
	}

	if !tools.IsExtra(body.ID) {
		fail(w, http.StatusBadRequest, "there is no group of tools called that")

		return
	}

	if err := s.brain.SetExtra(body.ID, body.On); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, map[string]any{"groups": s.brain.ExtrasNow(), "offered": s.builtInOffered()})
}

// toolUseLine is one line of the count as the Upkeep page shows it.
type toolUseLine struct {
	store.ToolUsed

	// State says where the name stands now: "offered", "old" (an older
	// name that still works and is no longer offered), "off" (in a group
	// that is switched off), "leaving" (in a group 2.0.0 is announced to
	// remove) or "other" (skills and integrations, counted together).
	State string `json:"state"`
}

func (s *Server) handleToolUse(w http.ResponseWriter, _ *http.Request) {
	used, err := s.brain.ToolUse()
	if err != nil {
		fail(w, http.StatusInternalServerError, "the counts could not be read: "+err.Error())

		return
	}

	old := map[string]bool{}

	for _, name := range tools.OldNames() {
		old[name] = true
	}

	leaving := map[string]bool{}

	for _, e := range tools.Extras() {
		if e.Leaving {
			leaving[e.ID] = true
		}
	}

	registry := s.brain.Agent.Registry
	lines := []toolUseLine{}
	total := 0

	for _, u := range used {
		line := toolUseLine{ToolUsed: u, State: "offered"}

		switch group := tools.ExtraOf(u.Name); {
		case u.Name == store.CountedSkill || u.Name == store.CountedIntegration:
			line.State = "other"
		case group != "" && leaving[group]:
			line.State = "leaving"
		case registry.Hidden(u.Name):
			line.State = "off"
		case old[u.Name] && u.Through == "":
			line.State = "old"
		}

		total += u.Times
		lines = append(lines, line)
	}

	// The names never called, which is the half of the answer that decides
	// what 2.0.0 removes: a list of what was used cannot show what was not.
	seen := map[string]bool{}

	for _, u := range used {
		seen[u.Name] = true
	}

	never := []string{}

	for _, e := range tools.Extras() {
		for _, name := range e.Tools {
			if !seen[name] {
				never = append(never, name)
			}
		}
	}

	ok(w, map[string]any{"used": lines, "total": total, "never": never})
}

func (s *Server) handleToolUseForget(w http.ResponseWriter, _ *http.Request) {
	n, err := s.brain.DB.ForgetToolUse()
	if err != nil {
		fail(w, http.StatusInternalServerError, "the counts could not be emptied: "+err.Error())

		return
	}

	ok(w, map[string]any{"forgotten": n})
}
