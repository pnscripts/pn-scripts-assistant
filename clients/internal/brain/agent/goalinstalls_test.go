package agent

import (
	"context"
	"encoding/json"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/risk"
	"pn-scripts-assistant/internal/brain/tools"
)

// goalInstalling is install_requirement as the loop sees it: it changes the
// machine and cannot say where it writes.
type goalInstalling struct{ counted }

func (goalInstalling) Risk() tools.Risk { return tools.Mutating }

/*
 * What its person allowed at the start of a goal (Brief.Installs) is let
 * past the project's limit, and only that: another recipe, or the same
 * one with nothing allowed, is refused as before, never put to its owner.
 */
func TestOnlyTheInstallsAllowedAtAGoalsStartPassItsProject(t *testing.T) {
	for _, c := range []struct {
		recipe  string
		allowed []string
		runs    bool
	}{
		{"spacekit", []string{"spacekit"}, true},
		{"spacekit", nil, false},
		{"godot", []string{"spacekit"}, false},
		{"Spacekit", []string{"spacekit"}, false},
		{"", []string{"spacekit"}, false},
	} {
		ran := 0

		loop, db := newLoop(t, goalInstalling{counted{name: "install_requirement", ran: &ran}})
		loop.MayI = func(string, string, bool, risk.Level) permits.Answer { return permits.Allow }

		conv, _ := db.NewConversation("t")

		calling := &scripted{replies: []llm.Response{{
			Content: "Installing it.",
			ToolCalls: []llm.ToolCall{{ID: "c1", Name: "install_requirement",
				Arguments: json.RawMessage(`{"recipe":"` + c.recipe + `"}`)}},
		}}}

		res, err := loop.RunBrief(context.Background(), conv, calling, nil,
			Brief{WithTools: true, Within: project("/home/p/game"), Installs: c.allowed})
		if err != nil {
			t.Fatal(err)
		}

		if (ran == 1) != c.runs {
			t.Errorf("%q with %v allowed: ran %d times", c.recipe, c.allowed, ran)
		}

		if !c.runs && (len(res.Pending) != 0 || len(res.Steps) != 1 || !res.Steps[0].Failed) {
			t.Errorf("%q with %v allowed: not refused as before: %+v", c.recipe, c.allowed, res)
		}
	}
}

func TestAllowedInstallIsOnlyInstallRequirement(t *testing.T) {
	args := json.RawMessage(`{"recipe":"spacekit"}`)

	if AllowedInstall([]string{"spacekit"}, writing{counted{name: "write_it"}}, args) {
		t.Error("another tool with the same argument was let through")
	}

	if !AllowedInstall([]string{"godot", "spacekit"}, goalInstalling{counted{name: "install_requirement"}}, args) {
		t.Error("an allowed install was not let through")
	}
}
