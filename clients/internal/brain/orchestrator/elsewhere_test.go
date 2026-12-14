package orchestrator

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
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

type countedExecutor struct{ runs *int }

func (countedExecutor) ID() string { return "claude-code" }

func (e countedExecutor) Run(context.Context, Job) Outcome {
	*e.runs++

	return Outcome{OK: true, Said: "done"}
}

/*
 * Choosing and running are two moments. An agent elsewhere chosen while
 * privacy was open (the first choice of a task, a fallback kept for later,
 * a session on the Code page) is asked again at the moment it would be
 * handed the work, and is handed nothing once work may not leave.
 */
func TestAnAgentElsewhereChosenEarlierIsNotRunOnceWorkMayNotLeave(t *testing.T) {
	open, runs := true, 0

	o := New(Sources{Elsewhere: func() bool { return open }})
	o.Executors = map[string]Executor{"claude-code": countedExecutor{&runs}, "here": countedExecutor{&runs}}

	elsewhere := Resource{ID: "claude-code", Kind: Agent, Title: "Claude Code", State: Available}

	ex, ok := o.ExecutorFor(elsewhere)
	if !ok {
		t.Fatal("no executor")
	}

	if out := ex.Run(context.Background(), Job{}); !out.OK || runs != 1 {
		t.Fatalf("open: %+v after %d runs", out, runs)
	}

	open = false

	out := ex.Run(context.Background(), Job{})

	if runs != 1 {
		t.Errorf("the agent was run %d times, want once: it was handed work after privacy closed", runs)
	}

	if out.OK || out.Failure == "" || !strings.Contains(out.Detail, "privacy") {
		t.Errorf("the refusal is %+v, want a failure that says privacy", out)
	}

	/*
	 * Being held is nothing the agent did. It is not written down as a
	 * failure of its own: that kept it away from the task, and counted
	 * against it when work was chosen, after privacy was opened again.
	 */
	db, err := store.Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	o.DB = db
	o.Note(elsewhere, Code, 7, 1, out, false)

	if runs, _ := db.Runs("", 10); len(runs) != 0 {
		t.Errorf("being held by privacy was recorded against the agent: %+v", runs)
	}

	if out.Failure == FailError || out.Failure == FailTimeout {
		t.Errorf("being held is told as the agent's own failure (%s)", out.Failure)
	}

	// One taken while closed refuses as well, and runs once opened.
	ex, _ = o.ExecutorFor(elsewhere)

	if out := ex.Run(context.Background(), Job{}); out.OK || runs != 1 {
		t.Errorf("taken while closed it ran: %+v", out)
	}

	open = true

	if out := ex.Run(context.Background(), Job{}); !out.OK || runs != 2 {
		t.Errorf("opened again: %+v after %d runs", out, runs)
	}

	// An agent that answers on this computer is not held.
	open = false

	here, _ := o.ExecutorFor(Resource{ID: "here", Kind: Agent, Local: true, State: Available})

	if out := here.Run(context.Background(), Job{}); !out.OK || runs != 3 {
		t.Errorf("an agent on this computer was held: %+v", out)
	}
}
