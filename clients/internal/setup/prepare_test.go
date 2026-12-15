package setup

import (
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/profiles"
	"pn-scripts-assistant/internal/preflight"
)

func piece(name string, state preflight.State, optional, root bool) preflight.Result {
	return preflight.Result{
		Requirement: preflight.Requirement{
			Name: name, Optional: optional, NeedsRoot: root,
			InstallCmd: func() []string { return []string{"true"} },
		},
		State: state,
	}
}

/*
 * The first run prepares in the background (73CM, FirstRun: „Подготвям
 * асистента за този компютър“): what it cannot answer without, in the
 * order the work has to happen, then the model chosen for this machine.
 * Nothing optional, and nothing that would put a password box on the screen
 * by itself: those are offered with a button.
 */
func TestTheFirstRunPreparesWhatItCannotAnswerWithout(t *testing.T) {
	results := []preflight.Result{
		piece("Ollama", preflight.Missing, false, false),
		piece("Chat model", preflight.Missing, false, false),
		piece("Embedding model", preflight.Missing, false, false),
		piece("Voice (speaking)", preflight.Missing, true, false),
		piece("Web engine (runtime)", preflight.Missing, false, true),
		piece("SQLite", preflight.OK, false, false),
	}

	plan, asks := preparePlan(results, false)

	if want := []string{"Ollama", "Embedding model", modelPrefix}; !reflect.DeepEqual(plan, want) {
		t.Fatalf("prepares %v, want %v", plan, want)
	}

	if want := []string{"Web engine (runtime)"}; !reflect.DeepEqual(asks, want) {
		t.Fatalf("offers %v for the password, want %v", asks, want)
	}

	// On the paid path the model is not fetched.
	if plan, _ := preparePlan(results, true); strings.Contains(strings.Join(plan, ","), modelPrefix) {
		t.Fatalf("the paid path fetches a model: %v", plan)
	}

	// With everything here there is nothing to do.
	done := []preflight.Result{piece("Ollama", preflight.OK, false, false), piece("Chat model", preflight.OK, false, false)}
	if plan, asks := preparePlan(done, false); len(plan) != 0 || len(asks) != 0 {
		t.Fatalf("a ready machine prepares %v and asks for %v", plan, asks)
	}

	// A model cannot be fetched while what runs models waits for a password.
	held := []preflight.Result{piece("Ollama", preflight.Missing, false, true), piece("Chat model", preflight.Missing, false, false)}
	if plan, _ := preparePlan(held, false); len(plan) != 0 {
		t.Fatalf("fetches a model with nothing to run it: %v", plan)
	}
}

// Pause stops the run, and a stopped run is not a failure.
func TestPauseStopsTheRunWithoutFailing(t *testing.T) {
	server, _ := startServer(t)

	started := make(chan struct{})
	server.mu.Lock()
	server.busy = true
	server.mu.Unlock()

	ctx := server.newRun()
	go func() {
		close(started)
		<-ctx.Done()
	}()
	<-started

	if out := postJSON(t, server.URL()+"/pause", `{}`); out["paused"] != true {
		t.Fatalf("pause answered %v", out)
	}

	if ctx.Err() == nil {
		t.Fatal("pause did not stop the run")
	}

	st := getJSON(t, server.URL()+"/state")
	prep, _ := st["prepare"].(map[string]any)

	if prep["paused"] != true || st["apply_failed"] == true {
		t.Fatalf("after a pause the state says %v and failed %v", prep, st["apply_failed"])
	}
}

/*
 * Step 1 of the first run is the profiles (73CM, FirstRun): eight cards
 * from the program's own catalogue, every profile behind „Покажи всички“,
 * and the choice written where the program reads it, with the guide going on
 * at its second step.
 */
func TestTheFirstRunOffersTheProgramsProfilesAndKeepsTheChoice(t *testing.T) {
	server, envPath := startServer(t)

	out := getJSON(t, server.URL()+"/profiles")
	cards, _ := out["cards"].([]any)

	if len(cards) != 8 {
		t.Fatalf("%d cards, the board has 8", len(cards))
	}

	for _, c := range cards {
		card := c.(map[string]any)
		key, _ := card["key"].(string)

		if !profiles.Known(key) || card["bg"] == "" || card["en"] == "" || card["what_bg"] == "" || card["what_en"] == "" {
			t.Errorf("card %v is not a profile of the program with both languages", card)
		}
	}

	total := 0
	for _, g := range out["groups"].([]any) {
		total += len(g.(map[string]any)["profiles"].([]any))
	}

	if total != len(profiles.Every()) || int(out["total"].(float64)) != total {
		t.Fatalf("all profiles: %d listed, %v said, %d in the catalogue", total, out["total"], len(profiles.Every()))
	}

	if r := postJSON(t, server.URL()+"/profiles", `{"chosen":["office","nothing-like-this"]}`); r["ok"] == true {
		t.Fatal("a profile the program does not know was kept")
	}

	if r := postJSON(t, server.URL()+"/profiles", `{"chosen":["smallbiz","office"]}`); r["ok"] != true {
		t.Fatalf("the choice was refused: %v", r)
	}

	cfg, err := config.LoadFrom(envPath)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(cfg.Profiles, profiles.Normalise([]string{"smallbiz", "office"})) || !cfg.ProfilesChosen || cfg.FirstRunFrom != 2 {
		t.Fatalf("kept %v (answered %v), guide at %d", cfg.Profiles, cfg.ProfilesChosen, cfg.FirstRunFrom)
	}

	// „Ще избера по-късно“ on a first run is an answer too: nothing chosen,
	// not asked again, the guide goes on. (On a brain set up before it
	// keeps what it has: TestSetupOpenedAgainKeepsTheProfilesAndTheGuide.)
	fresh, freshEnv := startServer(t)

	if r := postJSON(t, fresh.URL()+"/profiles", `{"chosen":[],"later":true}`); r["ok"] != true {
		t.Fatalf("later was refused: %v", r)
	}

	data, _ := os.ReadFile(freshEnv)
	if cfg, _ := config.LoadFrom(freshEnv); len(cfg.Profiles) != 0 || !cfg.ProfilesChosen || cfg.FirstRunFrom != 2 {
		t.Fatalf("later kept %v (answered %v, guide at %d) in %s", cfg.Profiles, cfg.ProfilesChosen, cfg.FirstRunFrom, data)
	}
}

// The setup window's tab wears the program's icon (owner 15.12.2026).
func TestTheSetupPageWearsTheIcon(t *testing.T) {
	server, _ := startServer(t)

	resp, err := http.Get(server.URL() + "/favicon.svg")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/svg+xml" || !strings.HasPrefix(string(body), "<svg") {
		t.Fatalf("the icon came back %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	if !strings.Contains(servedPage(), `<link rel="icon" type="image/svg+xml" href="/favicon.svg">`) {
		t.Fatal("the page does not name its icon")
	}
}
