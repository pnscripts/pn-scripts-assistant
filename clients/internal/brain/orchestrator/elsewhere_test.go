package orchestrator

import (
	"context"
	"strings"
	"testing"
)

/*
 * A coding agent that answers from its own service (Claude Code, Codex,
 * Cursor's agent) is a hosted model by another road: what it is handed and
 * what it reads go to that service. While privacy keeps this computer to
 * itself it is not chosen for any work, whatever the work policy prefers,
 * and it says why. Asked each time rather than kept with the discovery, so
 * closing privacy holds from the next decision, not a minute later.
 */
func TestAnAgentElsewhereIsNotChosenWhilePrivacyKeepsWorkHere(t *testing.T) {
	open := false

	can := map[string]int{Code: 9, Edit: 9, Plan: 9, Reason: 9, Write: 9, Chat: 9, "tools": 1}

	o := New(Sources{
		Elsewhere: func() bool { return open },
		Extra: []Resource{
			{ID: "claude-code", Kind: Agent, Title: "Claude Code", State: Available, Tier: Subscription, Executes: true, Can: can},
			{ID: "local:small", Kind: Model, Title: "a local model", State: Available, Local: true, Tier: Local, Can: can},
		},
	})

	need := Need{Work: Code, Files: true}

	d := o.Decide(context.Background(), need, Override{})
	if d.Primary == nil || d.Primary.ID != "local:small" {
		t.Fatalf("with privacy keeping work here it chose %+v, want the local model", d.Primary)
	}

	for _, r := range d.Fallbacks {
		if r.ID == "claude-code" {
			t.Error("the agent elsewhere is still a fallback")
		}
	}

	said := false

	for _, r := range d.Rejected {
		if r.ID == "claude-code" && strings.Contains(r.Why, "privacy") {
			said = true
		}
	}

	if !said {
		t.Errorf("nothing says why Claude Code was set aside: %+v", d.Rejected)
	}

	list, _ := o.Resources(context.Background())
	for _, r := range list {
		if r.ID == "claude-code" && r.State.Usable() {
			t.Error("the list still shows the agent elsewhere as usable")
		}

		if r.ID == "local:small" && !r.State.Usable() {
			t.Error("the local model was held back too")
		}
	}

	// Opened, it is chosen at the next decision: nothing waits for the
	// discovery to grow old.
	open = true

	d = o.Decide(context.Background(), need, Override{})
	if d.Primary == nil || d.Primary.ID != "claude-code" {
		t.Fatalf("with privacy open it chose %+v, want Claude Code (cloud preferred)", d.Primary)
	}

	// And closed again, it is gone at once.
	open = false

	d = o.Decide(context.Background(), need, Override{})
	if d.Primary == nil || d.Primary.ID != "local:small" {
		t.Fatalf("closed again it chose %+v, want the local model", d.Primary)
	}
}

// With nothing local, the work is not handed elsewhere: nobody does it.
func TestWithNothingLocalAnAgentElsewhereIsStillNotChosen(t *testing.T) {
	o := New(Sources{
		Elsewhere: func() bool { return false },
		Extra: []Resource{{ID: "codex", Kind: Agent, Title: "Codex", State: Available, Tier: Subscription, Executes: true,
			Can: map[string]int{Code: 9, "tools": 1}}},
	})

	if d := o.Decide(context.Background(), Need{Work: Code, Files: true}, Override{}); d.Primary != nil {
		t.Fatalf("it chose %+v although privacy keeps work here", d.Primary)
	}
}
