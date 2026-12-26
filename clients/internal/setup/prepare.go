package setup

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/profiles"
	"pn-scripts-assistant/internal/preflight"
)

/*
 * The first run as the boards draw it (73CM, FirstRun): one screen asking
 * what the assistant is for, and one press that prepares it for this
 * computer in the background (press.go). Every check, choice and fix of the
 * steps before is still there, behind „Подробности“; this file is the part
 * the front needs: what to prepare, a pause, and the profiles.
 */

// preparePlan is what the first screen's press fetches, in the order the
// work has to happen, and what it leaves for a button because it would ask
// for the administrator's password. Nothing optional: those are a choice.
func preparePlan(results []preflight.Result, paid bool) (plan, asks []string) {
	chatHere := false
	runner := false

	for _, r := range results {
		req := r.Requirement

		// On the paid path nothing that only runs a model here is fetched
		// (review 15.12.2026, C2): Ollama, the memory's model, a chat model.
		if paid && req.OnlyForLocalBrain {
			continue
		}

		if req.Name == "Chat model" {
			chatHere = r.State == preflight.OK

			continue
		}

		if req.Name == "Ollama" {
			runner = r.State == preflight.OK
		}

		if req.Optional || r.State == preflight.OK || !req.Installable() {
			continue
		}

		if req.NeedsRoot {
			asks = append(asks, req.Name)

			continue
		}

		if req.Name == "Ollama" {
			runner = true
		}

		plan = append(plan, req.Name)
	}

	// The model chosen for this machine (runOne reads an empty name so),
	// once there is something here, or on its way, to run it.
	if !paid && !chatHere && runner {
		plan = append(plan, modelPrefix)
	}

	return plan, asks
}

// newRun starts a run that Pause can stop, and stops any run before it.
// A pause that landed before the run had its context stops it at once
// (review N1); starting something on purpose clears the pause first
// (goOn).
func (s *Server) newRun() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	unfinished := preflight.UnfinishedModels()

	s.mu.Lock()
	if s.stop == nil {
		s.unfinished = unfinished
	}

	if s.stop != nil {
		s.stop()
	}

	s.stop = cancel

	if s.paused {
		cancel()
	}
	s.mu.Unlock()

	return ctx
}

// goOn clears a pause: somebody started something on purpose.
func (s *Server) goOn() {
	s.mu.Lock()
	s.paused = false
	s.mu.Unlock()
}

// afterRun is the end of every run: a „go on“ pressed while a paused run
// was still finishing starts the preparing again (review L2).
func (s *Server) afterRun() {
	s.mu.Lock()
	again := s.resume && !s.paused
	s.resume = false
	s.mu.Unlock()

	if again {
		if s.prepareAgain != nil {
			s.prepareAgain()

			return
		}

		s.startPrepare()
	}
}

// startPrepare works out the plan now and runs it.
func (s *Server) startPrepare() (plan, asks []string, started bool) {
	plan, asks = preparePlan(preflight.Check(), s.paidBrain())

	s.mu.Lock()
	busy := s.busy || s.finished || s.closing
	if !busy {
		s.plan = plan
	}
	s.mu.Unlock()

	if busy || len(plan) == 0 {
		return plan, asks, false
	}

	go func() {
		s.runSteps(plan, false)
		s.arrived()
	}()

	return plan, asks, true
}

// arrived ends what was pressed for once nothing of it is missing. A run
// that failed keeps it: the next start goes on.
func (s *Server) arrived() {
	if need := preflight.NeedInSetup(preflight.Check(), s.paidBrain()); !need.Silent && len(need.Pieces) == 0 {
		s.forgetPressed()
	}
}

// rootNow is whether the piece being installed runs as the administrator:
// once the password was given it cannot be stopped (review L1).
func (s *Server) rootNow(results []preflight.Result) bool {
	s.mu.Lock()
	target, busy := s.stepTarget, s.busy
	s.mu.Unlock()

	if !busy || target == "" {
		return false
	}

	for _, r := range results {
		if r.Requirement.Name == target {
			return r.Requirement.NeedsRoot
		}
	}

	return false
}

/*
 * handlePrepare starts the first run's download: the press of the button that
 * names it, or the going on with one that was pressed for before. What it is
 * for is written down first, so a computer that is switched off half way
 * goes on with exactly that.
 */
func (s *Server) handlePrepare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "post", http.StatusMethodNotAllowed)

		return
	}

	// A paused run still finishing a download it lets end: go on when it
	// ends, and say so now (review L2).
	s.mu.Lock()
	if s.busy && s.paused {
		s.paused, s.resume = false, true
		s.mu.Unlock()

		// The pause let go of it; pressed for again, it is written down again.
		if err := s.notePressed(preflight.NeedInSetup(preflight.Check(), s.paidBrain()).Names()); err != nil {
			s.writeJSON(w, map[string]any{"started": false, "error": err.Error()})

			return
		}

		s.writeJSON(w, map[string]any{"resumes": true})

		return
	}
	s.mu.Unlock()

	need := preflight.NeedInSetup(preflight.Check(), s.paidBrain())

	// Whoever asks: the page shows what it needs and what is free instead.
	if !need.Enough || need.Silent {
		s.goOn()
		s.writeJSON(w, map[string]any{"started": false, "cannot": true})

		return
	}

	// More than was pressed for, or nothing pressed: this is the press.
	if err := s.notePressed(need.Names()); err != nil {
		s.writeJSON(w, map[string]any{"started": false, "error": err.Error()})

		return
	}

	s.goOn()

	plan, asks, started := s.startPrepare()

	s.writeJSON(w, map[string]any{"plan": plan, "asks": asks, "started": started})
}

// handlePause stops what is being prepared. ollama keeps what it fetched,
// so preparing again goes on from there.
func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "post", http.StatusMethodNotAllowed)

		return
	}

	if s.rootNow(preflight.Check()) {
		s.writeJSON(w, map[string]any{"paused": false,
			"cannot": "This part is being installed as the administrator and cannot be stopped half way. Pause when it is done."})

		return
	}

	s.mu.Lock()
	if s.stop != nil {
		s.stop()
	}

	s.paused = true
	s.mu.Unlock()

	// Paused is the person's word: it does not go on after a restart by
	// itself, the button starts it again.
	s.forgetPressed()

	s.writeJSON(w, map[string]any{"paused": true})
}

// prepareState is the front's card: the plan, whether it is paused, and
// what waits for the password.
func (s *Server) prepareState(results []preflight.Result, paid bool) map[string]any {
	_, asks := preparePlan(results, paid)
	pausable := !s.rootNow(results)
	need := preflight.NeedInSetup(results, paid)
	pressed := s.pressed()

	s.mu.Lock()
	defer s.mu.Unlock()

	return map[string]any{
		"plan":     append([]string{}, s.plan...),
		"paused":   s.paused,
		"asks":     asks,
		"pausable": pausable,

		// What is missing and what it costs, for the button that asks.
		"need": need,

		// agreed: all of it was pressed for before this start of setup, so
		// the page goes on without asking a second time.
		"agreed": !s.beside && len(need.Pieces) > 0 && len(pressed) > 0 && within(need.Names(), pressed),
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

	// Setup opened again (Settings, the setup command) starts from what is
	// chosen (review C1).
	chosen, answered := []string{}, false
	if cfg, err := config.LoadFrom(s.envPath); err == nil {
		chosen, answered = append(chosen, cfg.Profiles...), cfg.ProfilesChosen
	}

	s.writeJSON(w, map[string]any{"cards": cards, "groups": groups, "total": total, "chosen": chosen, "answered": answered})
}

// saveProfiles keeps step 1's answer where the program reads it, and sends
// its guide on to step 2. An empty choice is „Ще избера по-късно“.
func (s *Server) saveProfiles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Chosen []string `json:"chosen"`
		Later  bool     `json:"later"`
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

	/*
	 * On a brain that was set up before (review C1): „later“ or nothing
	 * ticked keeps what it has, and its guide, finished long ago, is not
	 * started again. Only a first answer sends the guide on to step 2.
	 */
	before, _ := config.LoadFrom(s.envPath)

	if before.ProfilesChosen && (body.Later || len(body.Chosen) == 0) {
		s.writeJSON(w, map[string]any{"ok": true, "kept": true})

		return
	}

	// "all" beside a pick is the pick: a brain set to every profile is
	// narrowed from here (second review, C3).
	picked := []string{}
	for _, k := range body.Chosen {
		if k != profiles.All {
			picked = append(picked, k)
		}
	}

	if len(picked) == 0 {
		picked = body.Chosen
	}

	settings := [][2]string{
		{"BRAIN_PROFILES", strings.Join(profiles.Normalise(picked), ",")},
		{"BRAIN_PROFILES_CHOSEN", "yes"},
	}

	if !before.ProfilesChosen {
		settings = append(settings, [2]string{"BRAIN_FIRST_RUN_FROM", "2"})
	}

	err := s.writeSettings(0o600, settings...)
	if err != nil {
		s.writeJSON(w, map[string]any{"ok": false, "error": err.Error()})

		return
	}

	s.writeJSON(w, map[string]any{"ok": true})
}
