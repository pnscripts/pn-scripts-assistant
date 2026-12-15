package setup

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"pn-scripts-assistant/internal/brain/profiles"
	"pn-scripts-assistant/internal/preflight"
)

/*
 * The first run as the boards draw it (73CM, FirstRun): one screen asking
 * what the assistant is for, while the assistant is prepared for this
 * computer in the background. Every check, choice and fix of the steps
 * before is still there, behind „Подробности“; this file is the part the
 * front needs: what to prepare, a pause, and the profiles.
 */

// preparePlan is what the first run fetches by itself, in the order the
// work has to happen, and what it leaves for a button because it would ask
// for the administrator's password. Nothing optional: those are a choice.
func preparePlan(results []preflight.Result, paid bool) (plan, asks []string) {
	held := false
	chatHere := false

	for _, r := range results {
		req := r.Requirement

		if req.Name == "Chat model" {
			chatHere = r.State == preflight.OK

			continue
		}

		if req.Optional || r.State == preflight.OK || !req.Installable() {
			continue
		}

		if req.NeedsRoot {
			asks = append(asks, req.Name)

			// What runs models waits for the password, so no model yet.
			if req.Name == "Ollama" {
				held = true
			}

			continue
		}

		plan = append(plan, req.Name)
	}

	// The model chosen for this machine (runOne reads an empty name so).
	if !paid && !chatHere && !held {
		plan = append(plan, modelPrefix)
	}

	return plan, asks
}

// newRun starts a run that Pause can stop, and stops any run before it.
func (s *Server) newRun() context.Context {
	ctx, cancel := context.WithCancel(context.Background())

	s.mu.Lock()
	if s.stop != nil {
		s.stop()
	}

	s.stop = cancel
	s.paused = false
	s.mu.Unlock()

	return ctx
}

// handlePrepare starts the first run's background preparation.
func (s *Server) handlePrepare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "post", http.StatusMethodNotAllowed)

		return
	}

	plan, asks := preparePlan(preflight.Check(), s.paidBrain())

	s.mu.Lock()
	busy := s.busy
	if !busy {
		s.plan = plan
	}
	s.mu.Unlock()

	if !busy && len(plan) > 0 {
		go s.applyAll(plan)
	}

	s.writeJSON(w, map[string]any{"plan": plan, "asks": asks, "started": !busy && len(plan) > 0})
}

// handlePause stops what is being prepared. ollama keeps what it fetched,
// so preparing again goes on from there.
func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "post", http.StatusMethodNotAllowed)

		return
	}

	s.mu.Lock()
	if s.stop != nil {
		s.stop()
	}

	s.paused = true
	s.mu.Unlock()

	s.writeJSON(w, map[string]any{"paused": true})
}

// prepareState is the front's card: the plan, whether it is paused, and
// what waits for the password.
func (s *Server) prepareState(results []preflight.Result, paid bool) map[string]any {
	_, asks := preparePlan(results, paid)

	s.mu.Lock()
	defer s.mu.Unlock()

	return map[string]any{
		"plan":   append([]string{}, s.plan...),
		"paused": s.paused,
		"asks":   asks,
	}
}

/*
 * The eight cards of the first run's board, in its order, with the board's
 * short lines; the names are the catalogue's. Every other profile is behind
 * „Покажи всички“.
 */
var firstRunCards = []struct{ key, whatEN, whatBG string }{
	{"office", "Contracts, spreadsheets, mail, calendar", "Договори, таблици, поща, календар"},
	{"smallbiz", "Invoices and VAT, quotes, customers", "Фактури и ДДС, оферти, клиенти"},
	{"student", "Lessons, tests, explanations", "Уроци, тестове, обяснения"},
	{"home", "Chores, family calendar, activities", "Задачи, семеен календар, занимания"},
	{"money", "Budget, bills, savings", "Бюджет, сметки, спестявания"},
	{"writing", "Letters, long texts, editing", "Писма, дълги текстове, редакция"},
	{"languages", "Translation, vocabulary, grammar", "Превод, речник, граматика"},
	{"photo", "Editing, composition, colour", "Обработка, композиция, цветове"},
}

func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		s.saveProfiles(w, r)

		return
	}

	cards := make([]map[string]string, 0, len(firstRunCards))

	for _, c := range firstRunCards {
		p, ok := profiles.Get(c.key)
		if !ok {
			continue
		}

		cards = append(cards, map[string]string{
			"key": p.Key, "en": p.EN, "bg": p.BG, "what_en": c.whatEN, "what_bg": c.whatBG,
		})
	}

	groups := []map[string]any{}
	total := 0

	for _, g := range profiles.Read().Groups {
		list := []map[string]string{}

		for _, p := range g.Profiles {
			list = append(list, map[string]string{"key": p.Key, "en": p.EN, "bg": p.BG, "what_en": p.WhatEN, "what_bg": p.WhatBG})
		}

		total += len(list)
		groups = append(groups, map[string]any{"key": g.Key, "en": g.EN, "bg": g.BG, "profiles": list})
	}

	s.writeJSON(w, map[string]any{"cards": cards, "groups": groups, "total": total})
}

// saveProfiles keeps step 1's answer where the program reads it, and sends
// its guide on to step 2. An empty choice is „Ще избера по-късно“.
func (s *Server) saveProfiles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Chosen []string `json:"chosen"`
	}

	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil || len(body.Chosen) > 64 {
		s.writeJSON(w, map[string]any{"ok": false, "error": "that could not be read"})

		return
	}

	for _, k := range body.Chosen {
		if !profiles.Known(k) {
			s.writeJSON(w, map[string]any{"ok": false, "error": "there is no profile called " + k})

			return
		}
	}

	err := s.writeSettings(0o600,
		[2]string{"BRAIN_PROFILES", strings.Join(profiles.Normalise(body.Chosen), ",")},
		[2]string{"BRAIN_PROFILES_CHOSEN", "yes"},
		[2]string{"BRAIN_FIRST_RUN_FROM", "2"},
	)
	if err != nil {
		s.writeJSON(w, map[string]any{"ok": false, "error": err.Error()})

		return
	}

	s.writeJSON(w, map[string]any{"ok": true})
}
