package brain

import (
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/risk"
)

/*
 * Asking by default (1.6.0, ADR 0009), as the brain acts on it: a new brain
 * asks before writing to an online calendar, sending, installing and the
 * rest, both in a conversation and in a task, and the Day screen says so.
 */
func TestANewBrainAsksBeforeWhatCannotBeTakenBack(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")

	b := testBrain(t)

	if f := b.Freedom(); f != permits.WhatIveAllowed {
		t.Fatalf("a new brain is on %q, want granted", f)
	}

	if b.Unbounded() || b.Agent.EverythingAllowed() || b.Agent.NothingAsks() {
		t.Fatal("a new brain lets everything through")
	}

	for _, tool := range []string{"write_calendar", "send_email", "send_draft", "install_requirement",
		"remove_a_part", "run_command", "write_file"} {
		if got := b.Agent.MayI("", tool, true, risk.Low); got != permits.Ask {
			t.Errorf("%s on a new brain: %v, want ask", tool, got)
		}

		if got := b.TaskAgent.MayI("", tool, true, risk.Low); got != permits.Ask {
			t.Errorf("%s in a task on a new brain: %v, want ask", tool, got)
		}
	}

	asks := b.calendarAsks()
	if len(asks) == 0 {
		t.Fatal("no calendar write is there to ask about")
	}

	for name, got := range asks {
		if got != permits.Ask {
			t.Errorf("the Day screen would say %s writes without asking: %v", name, got)
		}
	}

	if !strings.Contains(b.howItActs("Alex"), "pauses") {
		t.Errorf("the model is told it acts freely: %q", b.howItActs("Alex"))
	}
}

// „Само за важното“ reaches both loops, and only when it is the setting.
func TestOnlyWhatMattersReachesTheConversationAndTheTasks(t *testing.T) {
	b := testBrain(t)

	for _, f := range []permits.Freedom{permits.AskEveryTime, permits.WhatIveAllowed, permits.Everything} {
		b.UseFreedom(string(f))

		if b.Agent.AsksOnlyWhatMatters() || b.TaskAgent.AsksOnlyWhatMatters() {
			t.Errorf("%s reads as „Само за важното“", f)
		}
	}

	if _, err := b.UseFreedom("important"); err != nil {
		t.Fatal(err)
	}

	if !b.Agent.AsksOnlyWhatMatters() || !b.TaskAgent.AsksOnlyWhatMatters() {
		t.Error("„Само за важното“ did not reach both loops")
	}

	if b.Unbounded() {
		t.Error("„Само за важното“ lifted the limits of acting freely")
	}

	if s := b.howItActs("Alex"); !strings.Contains(s, "cannot be put back") {
		t.Errorf("the model is not told what it asks about: %q", s)
	}

	if s := b.howItAsks(); !strings.Contains(s, "cannot be put back") {
		t.Errorf("its person is not told what it asks about: %q", s)
	}
}

// Choosing under Permissions is a choice: written as one, and the notice of
// the upgrade is over.
func TestChoosingHowMuchItAsksIsWrittenAsAChoice(t *testing.T) {
	b := testBrain(t)

	if _, err := b.ChangeConfig(func(cfg *config.Config) { cfg.AskingChanged = true }); err != nil {
		t.Fatal(err)
	}

	if _, err := b.UseFreedom("everything"); err != nil {
		t.Fatal(err)
	}

	got, err := config.Load(b.Root)
	if err != nil {
		t.Fatal(err)
	}

	if got.Freedom != "everything" || !got.FreedomChosen || got.AskingChanged {
		t.Errorf("chose everything: file says %q, chosen %v, notice %v", got.Freedom, got.FreedomChosen, got.AskingChanged)
	}

	// Seeing the notice ends it, and changes nothing else.
	if _, err := b.ChangeConfig(func(cfg *config.Config) { cfg.AskingChanged = true }); err != nil {
		t.Fatal(err)
	}

	if err := b.AskingNoticeSeen(); err != nil {
		t.Fatal(err)
	}

	got, _ = config.Load(b.Root)
	if got.AskingChanged || got.Freedom != "everything" {
		t.Errorf("after the notice: %q, notice %v", got.Freedom, got.AskingChanged)
	}

	if _, err := b.UseFreedom("whatever"); err == nil || !strings.Contains(err.Error(), "important") {
		t.Errorf("an unknown level is not refused with the four choices: %v", err)
	}
}
