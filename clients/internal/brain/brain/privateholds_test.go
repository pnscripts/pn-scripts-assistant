package brain

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/codeagent"
	"pn-scripts-assistant/internal/brain/llm"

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

	if b.Mode() != "private" || b.Router.Mode() != "private" {
		t.Fatalf("a new brain is %q (router %q), want private", b.Mode(), b.Router.Mode())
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

/*
 * Privacy closed while a task is on the Code page: the task was given to an
 * agent elsewhere while that was allowed, and its session is still there.
 * Asked to change its work now, it hands nothing more to that agent: the
 * session used to keep the road it was started with for as long as it lived.
 */
func TestClosingPrivacyHoldsATaskAlreadyOnTheCodePage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	var jobs []orchestrator.Job

	b := agentBrain(t, fakeAgent{jobs: &jobs})

	folder := filepath.Join(t.TempDir(), "project")
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "readme.md"), []byte("x\n"), 0o644)

	if err := b.StartCode(context.Background(), CodeTask{Folder: folder, Task: "Write the notes.", Access: codeagent.InFolder,
		Agent: "claude-code"}); err != nil {
		t.Fatal(err)
	}

	waitCode(t, b, codeagent.Ready)

	if len(jobs) != 1 {
		t.Fatalf("open: the agent was started %d times, want 1", len(jobs))
	}

	if _, err := b.UsePrivacy("private"); err != nil {
		t.Fatal(err)
	}

	if _, err := b.FixCode("Add a heading."); !errors.Is(err, ErrCodePrivacy) {
		t.Errorf("a fix after privacy closed: %v, want the privacy refusal", err)
	}

	time.Sleep(300 * time.Millisecond)

	if len(jobs) != 1 {
		t.Fatalf("after privacy closed the agent was handed the folder again: %d starts", len(jobs))
	}

	// What it had done still waits, and can be turned down.
	if err := b.CancelCode(); err != nil {
		t.Errorf("the waiting work cannot be turned down: %v", err)
	}
}

// And the road itself is asked each time it is taken, whoever holds it: a
// session made while privacy was open does not carry that with it.
func TestARoadElsewhereMadeWhileOpenIsClosedWithPrivacy(t *testing.T) {
	var jobs []orchestrator.Job

	b := agentBrain(t, fakeAgent{jobs: &jobs})

	cfg := codeagent.Config{Access: codeagent.InFolder}
	if err := b.codeByAgent(&cfg, "claude-code"); err != nil {
		t.Fatal(err)
	}

	if _, err := b.UsePrivacy("research"); err != nil {
		t.Fatal(err)
	}

	if _, err := cfg.Agent(context.Background(), t.TempDir(), "Write the notes."); err == nil || !strings.Contains(err.Error(), "privacy") {
		t.Errorf("the agent's road after privacy closed: %v, want a refusal that says privacy", err)
	}

	if len(jobs) != 0 {
		t.Fatalf("the agent was started %d times after privacy closed", len(jobs))
	}

	// A model of a service, reached with the person's key.
	hosted := &countingProvider{name: "openai"}

	b.Router = llm.NewRouter(llm.ModeOpen, llm.Local, hosted)

	chatter := b.codeChatter("openai")

	if _, err := chatter.Chat(context.Background(), llm.Request{}); err != nil || hosted.asked != 1 {
		t.Fatalf("open: %v, asked %d times", err, hosted.asked)
	}

	b.Router.UseMode(llm.ModePrivate)

	var refused llm.NotAllowed

	if _, err := chatter.Chat(context.Background(), llm.Request{}); !errors.As(err, &refused) {
		t.Errorf("the hosted model after privacy closed: %v, want the privacy refusal", err)
	}

	if hosted.asked != 1 {
		t.Errorf("the hosted model was asked %d times, want once", hosted.asked)
	}
}

type countingProvider struct {
	name  string
	asked int
}

func (p *countingProvider) Name() string { return p.name }

func (p *countingProvider) Chat(context.Context, llm.Request) (llm.Response, error) {
	p.asked++

	return llm.Response{}, nil
}

func (p *countingProvider) Available(context.Context) bool { return true }
