package setup

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/preflight"
)

/*
 * Review of 15.12.2026, C1: setup opened again on a brain that is already
 * set up (Settings, `pn-scripts-assistant setup`) shows the profiles it
 * has, and „Ще избера по-късно“ or Continue with nothing ticked leaves them
 * and the finished guide alone.
 */
func TestSetupOpenedAgainKeepsTheProfilesAndTheGuide(t *testing.T) {
	server, envPath := startServer(t)

	data, _ := os.ReadFile(envPath)
	os.WriteFile(envPath, append(data, []byte("BRAIN_PROFILES=office,money\nBRAIN_PROFILES_CHOSEN=yes\n")...), 0o600)

	out := getJSON(t, server.URL()+"/profiles")
	if out["answered"] != true || !reflect.DeepEqual(out["chosen"], []any{"office", "money"}) {
		t.Fatalf("setup opened again shows %v (answered %v)", out["chosen"], out["answered"])
	}

	for _, body := range []string{`{"chosen":[],"later":true}`, `{"chosen":[]}`} {
		if r := postJSON(t, server.URL()+"/profiles", body); r["ok"] != true {
			t.Fatalf("%s was refused: %v", body, r)
		}

		cfg, _ := config.LoadFrom(envPath)
		if !reflect.DeepEqual(cfg.Profiles, []string{"office", "money"}) || !cfg.ProfilesChosen || cfg.FirstRunFrom != 0 {
			t.Fatalf("%s left %v (answered %v), guide at %d", body, cfg.Profiles, cfg.ProfilesChosen, cfg.FirstRunFrom)
		}
	}

	// A change is kept, and the guide is still not started again.
	postJSON(t, server.URL()+"/profiles", `{"chosen":["writing"]}`)

	if cfg, _ := config.LoadFrom(envPath); !reflect.DeepEqual(cfg.Profiles, []string{"writing"}) || cfg.FirstRunFrom != 0 {
		t.Fatalf("a change came out as %v, guide at %d", cfg.Profiles, cfg.FirstRunFrom)
	}

	// The page starts from what the server says is chosen.
	if !strings.Contains(setupPage, `front.chosen = (front.catalogue.chosen || []).filter(k => k !== "all");`) {
		t.Fatal("the page does not start from the chosen profiles")
	}
}

// C2: on the paid path nothing that only runs a local model is fetched.
func TestThePaidPathFetchesNothingForALocalModel(t *testing.T) {
	local := func(name string) preflight.Result {
		r := piece(name, preflight.Missing, false, false)
		r.Requirement.OnlyForLocalBrain = true

		return r
	}

	results := []preflight.Result{local("Ollama"), local("Chat model"), local("Embedding model"), piece("SQLite", preflight.Missing, false, false)}

	plan, _ := preparePlan(results, true)
	if !reflect.DeepEqual(plan, []string{"SQLite"}) {
		t.Fatalf("the paid path prepares %v, want only [SQLite]", plan)
	}

	for _, name := range []string{"Ollama", "Embedding model", modelPrefix} {
		for _, p := range plan {
			if p == name {
				t.Errorf("the paid path fetches %s", name)
			}
		}
	}

	// A model is not fetched with nothing here to run it.
	noRunner := []preflight.Result{{Requirement: preflight.Requirement{Name: "Ollama"}, State: preflight.Missing}, local("Chat model")}
	if plan, _ := preparePlan(noRunner, false); len(plan) != 0 {
		t.Fatalf("fetches %v with nothing to run a model", plan)
	}
}

/*
 * L1: a piece installed as the administrator cannot be stopped once the
 * password was given. Pause says so and lets it finish, so it is recorded
 * (and can be taken back) like any other.
 */
func TestPauseDoesNotPretendToStopARootInstall(t *testing.T) {
	server, _ := startServer(t)

	root := ""
	for _, r := range preflight.Check() {
		if r.Requirement.NeedsRoot {
			root = r.Requirement.Name

			break
		}
	}

	if root == "" {
		t.Skip("nothing here needs the administrator")
	}

	server.mu.Lock()
	server.busy, server.stepTarget = true, root
	server.mu.Unlock()

	ctx := server.newRun()

	out := postJSON(t, server.URL()+"/pause", `{}`)
	if out["paused"] == true || out["cannot"] == nil {
		t.Fatalf("pause during %s answered %v", root, out)
	}

	if ctx.Err() != nil {
		t.Fatal("pause stopped an install it cannot stop")
	}

	if st := getJSON(t, server.URL()+"/state"); st["prepare"].(map[string]any)["pausable"] != false {
		t.Fatal("the card offers Pause during an administrator's install")
	}
}

/*
 * L2: „Продължи подготовката“ works at the first press, also while the
 * paused run is still finishing a download it lets end.
 */
func TestGoingOnWorksWhileThePausedRunFinishes(t *testing.T) {
	server, _ := startServer(t)

	again := make(chan bool, 1)
	server.prepareAgain = func() { again <- true }

	server.mu.Lock()
	server.busy, server.paused = true, true
	server.mu.Unlock()

	if out := postJSON(t, server.URL()+"/prepare", `{}`); out["resumes"] != true {
		t.Fatalf("going on while the run finishes answered %v", out)
	}

	if st := getJSON(t, server.URL()+"/state"); st["prepare"].(map[string]any)["paused"] != false {
		t.Fatal("the card still says paused after going on")
	}

	// The paused run ends: preparing starts again by itself.
	server.mu.Lock()
	server.busy = false
	server.mu.Unlock()
	server.applyAll(nil)

	select {
	case <-again:
	default:
		t.Fatal("preparing did not go on when the paused run ended")
	}
}

// N1: a pause that lands before the run has its context is not lost.
func TestAPauseBeforeTheRunStartsIsKept(t *testing.T) {
	server, _ := startServer(t)

	server.mu.Lock()
	server.paused = true
	server.mu.Unlock()

	if ctx := server.newRun(); ctx.Err() == nil {
		t.Fatal("a run started after a pause was not stopped")
	}
}

// Second review, C3: a brain set to every profile ("all") can be narrowed
// from setup; the pick is kept, not swallowed by "all".
func TestEveryProfileCanBeNarrowedFromSetup(t *testing.T) {
	server, envPath := startServer(t)

	data, _ := os.ReadFile(envPath)
	os.WriteFile(envPath, append(data, []byte("BRAIN_PROFILES=all\nBRAIN_PROFILES_CHOSEN=yes\n")...), 0o600)

	for _, body := range []string{`{"chosen":["all","office"]}`, `{"chosen":["office"]}`} {
		if r := postJSON(t, server.URL()+"/profiles", body); r["ok"] != true {
			t.Fatalf("%s was refused: %v", body, r)
		}

		if cfg, _ := config.LoadFrom(envPath); !reflect.DeepEqual(cfg.Profiles, []string{"office"}) {
			t.Fatalf("%s kept %v", body, cfg.Profiles)
		}
	}

	if !strings.Contains(setupPage, `front.chosen = (front.catalogue.chosen || []).filter(k => k !== "all");`) {
		t.Fatal("the page starts with \"all\" ticked where no card can untick it")
	}
}

// Second review, N8: a start refused because something is running does not
// take the pause away.
func TestARefusedStartKeepsThePause(t *testing.T) {
	server, _ := startServer(t)

	server.mu.Lock()
	server.busy, server.paused = true, true
	server.mu.Unlock()

	for _, path := range []string{"/install?name=nothing", "/apply", "/choose-model"} {
		postJSON(t, server.URL()+path, `{"steps":[]}`)
	}

	server.mu.Lock()
	paused := server.paused
	server.mu.Unlock()

	if !paused {
		t.Fatal("a refused start took the pause away")
	}
}

// Third review, N11: the run /prepare starts keeps a pause that landed
// before it took the lock; a start the person pressed clears it.
func TestPreparingKeepsAPauseThatCameFirst(t *testing.T) {
	server, _ := startServer(t)

	server.mu.Lock()
	server.paused = true
	server.mu.Unlock()
	server.runSteps(nil, false)

	server.mu.Lock()
	kept := server.paused
	server.mu.Unlock()

	if !kept {
		t.Fatal("preparing took away a pause that came before it")
	}

	server.applyAll(nil)

	server.mu.Lock()
	kept = server.paused
	server.mu.Unlock()

	if kept {
		t.Fatal("a start the person pressed kept the old pause")
	}
}
