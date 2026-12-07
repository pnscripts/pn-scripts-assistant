package brain

import (
	"context"
	"io"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/provision"
	"pn-scripts-assistant/internal/brain/tasks"
)

/*
 * What a plan will install: a recipe named by its id or title as a word of
 * its own, installable from here, and not here yet. Each line says what a
 * single install's card says (size, source).
 */
func TestAPlanNamesWhatItWillInstall(t *testing.T) {
	b := goalBrain(t, "", "granted", io.Discard)

	missing := func() (string, string, bool) { return "", "", false }
	present := func() (string, string, bool) { return "/usr/bin/git", "2.47", true }
	install := func(context.Context, io.Writer) error { return nil }

	b.recipesOnce.Do(func() {
		b.recipes = provision.NewBook(
			provision.Recipe{ID: "spacekit", Title: "Spacekit", Kind: provision.Tool, Source: "spacekit.example", Size: "1MB", Find: missing, Install: install},
			provision.Recipe{ID: "godot", Title: "Godot Engine", Kind: provision.Tool, Source: "godotengine.org", Size: "60MB", Find: missing, Install: install},
			provision.Recipe{ID: "git", Title: "Git", Kind: provision.Tool, Find: present, Install: install},
			provision.Recipe{ID: "node", Title: "Node.js", Kind: provision.Tool, Find: missing, Install: install},
			provision.Recipe{ID: "unity", Title: "Unity", Kind: provision.Tool, Find: missing, Manual: "from the Unity Hub"},
			provision.Recipe{ID: "pandoc", Title: "Pandoc", Kind: provision.Tool, Find: missing, Install: install, NeedsRoot: true},
		)
	})

	got := b.plannedInstalls([]string{
		"Install Spacekit, then commit with git",
		"Export the build with GODOT ENGINE",
		"Draw the nodes of the star map; make it feel like Unity games",
		"Write its manual with pandoc",
	})

	var ids []string
	for _, p := range got {
		ids = append(ids, p.ID)

		if p.Line == "" || p.LineBG == "" {
			t.Errorf("%s has no line: %+v", p.ID, p)
		}
	}

	if strings.Join(ids, ",") != "godot,spacekit" {
		t.Errorf("planned installs %v, want godot and spacekit only (git is here, node is not named, unity is not installed from here, pandoc needs the administrator)", ids)
	}

	for _, p := range got {
		if p.ID == "spacekit" && (!strings.Contains(p.Line, "Spacekit") || !strings.Contains(p.Line, "spacekit.example") || !strings.Contains(p.LineBG, "Инсталиране на Spacekit")) {
			t.Errorf("the line: %+v", p)
		}
	}
}

/*
 * Goal mode's question at its start is answered on its card, in the window,
 * and nowhere else: "approve everything waiting" said in a conversation,
 * which any program here can start and a page read in it can ask for,
 * would lift a goal's project limit for good (review of this change).
 */
func TestTheInstallsCardIsAnsweredOnlyOnTheCard(t *testing.T) {
	b := goalBrain(t, "", "granted", io.Discard)

	id, err := b.DB.RecordInvocationIn(0, tasks.GoalInstallsTool, `{"recipes":["godot"]}`, "Always asked (installing software): x", "x", "mutating")
	if err != nil {
		t.Fatal(err)
	}

	listed, err := b.PendingActions()
	if err != nil {
		t.Fatal(err)
	}

	for _, item := range listed {
		if item.ID == id {
			t.Error("the installs card is offered to decide_waiting")
		}
	}

	for _, yes := range []bool{true, false} {
		if _, err := b.DecideAction(context.Background(), id, yes); err == nil {
			t.Errorf("decided by number (yes %v)", yes)
		}
	}

	if inv, _ := b.DB.Invocation(id); inv == nil || inv.Status != "pending" {
		t.Errorf("the card was decided: %+v", inv)
	}
}

// A card of this name that no goal waits on allows nothing, even said yes
// to in the window.
func TestAnInstallsCardNoGoalWaitsOnAllowsNothing(t *testing.T) {
	b := goalBrain(t, "", "granted", io.Discard)

	id, err := b.DB.RecordInvocationIn(0, tasks.GoalInstallsTool, `{"recipes":["godot"]}`, "x", "x", "mutating")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := b.Decide(context.Background(), id, true); err == nil {
		t.Error("a card no goal waits on was said yes to")
	}

	if inv, _ := b.DB.Invocation(id); inv == nil || inv.Status == "done" {
		t.Errorf("it counts as allowed: %+v", inv)
	}
}
