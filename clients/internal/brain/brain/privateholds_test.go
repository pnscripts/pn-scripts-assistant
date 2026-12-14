package brain

import (
	"context"
	"errors"
	"testing"

	"pn-scripts-assistant/internal/brain/orchestrator"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * Private means no model elsewhere, by any road (1.6.0, ADR 0011).
 *
 * The router already refuses a hosted provider. A coding agent signed in to
 * its own service, and the person's own Claude, are hosted models reached
 * another way: what they are handed goes to that service. A new brain is
 * private, so none of them is started, offered to the model or chosen for
 * project work until its person opens privacy in the window.
 */

func TestAPrivateBrainHandsNothingToACodingAgent(t *testing.T) {
	var jobs []orchestrator.Job

	b := agentBrain(t, fakeAgent{jobs: &jobs})

	if _, err := b.UsePrivacy("private"); err != nil {
		t.Fatal(err)
	}

	_, err := b.AskCodingAgent(context.Background(), "claude-code", t.TempDir(), "Write the notes.", tools.ReachFolder)
	if !errors.Is(err, ErrPrivacyKeepsItHere) {
		t.Errorf("a private brain asked the agent, or refused for another reason: %v", err)
	}

	if len(jobs) != 0 {
		t.Fatalf("the agent was started %d times with privacy private", len(jobs))
	}

	for _, a := range b.CodingAgents() {
		if a.Ready {
			t.Errorf("%s is offered as ready with privacy private", a.Title)
		}
	}

	if !b.Agent.OffLimits("ask_coding_agent") {
		t.Error("ask_coding_agent is still offered to the model with privacy private")
	}

	// Research keeps the answering model here as well.
	if _, err := b.UsePrivacy("research"); err != nil {
		t.Fatal(err)
	}

	if _, err := b.AskCodingAgent(context.Background(), "claude-code", t.TempDir(), "Write the notes.", tools.ReachFolder); !errors.Is(err, ErrPrivacyKeepsItHere) {
		t.Errorf("research: %v", err)
	}

	if len(jobs) != 0 {
		t.Fatalf("the agent was started with privacy research")
	}

	// Opened by its person, it is asked.
	if _, err := b.UsePrivacy("open"); err != nil {
		t.Fatal(err)
	}

	if b.Agent.OffLimits("ask_coding_agent") {
		t.Error("ask_coding_agent is held back although privacy is open")
	}

	if _, err := b.AskCodingAgent(context.Background(), "claude-code", t.TempDir(), "Write the notes.", tools.ReachFolder); err != nil {
		t.Fatal(err)
	}

	if len(jobs) != 1 {
		t.Fatalf("open: the agent was started %d times, want 1", len(jobs))
	}
}

func TestAPrivateBrainDoesNotAskClaude(t *testing.T) {
	b := quietBrain(t)

	for _, mode := range []string{"private", "research"} {
		if _, err := b.UsePrivacy(mode); err != nil {
			t.Fatal(err)
		}

		for _, way := range []string{tools.ClaudeCodeWay, tools.ClaudeKeyWay} {
			if _, err := b.AskClaude(context.Background(), way, "What is in this file?", nil); !errors.Is(err, ErrPrivacyKeepsItHere) {
				t.Errorf("%s, %s: asked, or refused for another reason: %v", mode, way, err)
			}
		}

		for _, w := range b.ClaudeWays() {
			if w.Ready {
				t.Errorf("%s: %s is offered as ready", mode, w.Title)
			}
		}

		if !b.Agent.OffLimits("ask_claude") {
			t.Errorf("%s: ask_claude is still offered to the model", mode)
		}
	}

	if _, err := b.UsePrivacy("open"); err != nil {
		t.Fatal(err)
	}

	// Open: it goes on to the way itself, which here has no key.
	if _, err := b.AskClaude(context.Background(), tools.ClaudeKeyWay, "What is in this file?", nil); err == nil || errors.Is(err, ErrPrivacyKeepsItHere) {
		t.Errorf("open: %v", err)
	}

	if b.Agent.OffLimits("ask_claude") {
		t.Error("ask_claude is held back although privacy is open")
	}
}

// A brain nobody has set anything on is private, so all of the above holds
// from the first start.
func TestANewBrainStartsWithNoModelElsewhere(t *testing.T) {
	var jobs []orchestrator.Job

	b := privateAgentBrain(t, fakeAgent{jobs: &jobs})

	if b.Mode != "private" || b.Router.Mode() != "private" {
		t.Fatalf("a new brain is %q (router %q), want private", b.Mode, b.Router.Mode())
	}

	if b.mayReadProfileTo("anthropic") {
		t.Error("a new brain would send the profile to a hosted model")
	}

	if _, err := b.AskCodingAgent(context.Background(), "claude-code", t.TempDir(), "Write the notes.", tools.ReachFolder); !errors.Is(err, ErrPrivacyKeepsItHere) {
		t.Errorf("%v", err)
	}

	d := b.Orchestrator().Decide(context.Background(), orchestrator.Need{Work: orchestrator.Code, Files: true}, orchestrator.Override{})
	if d.Primary != nil && !d.Primary.Local {
		t.Errorf("project work would go to %s", d.Primary.Title)
	}

	if len(jobs) != 0 {
		t.Fatal("the agent was started")
	}
}
