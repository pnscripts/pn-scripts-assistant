package brain

import (
	"encoding/json"
	"path/filepath"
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

	note, _ := b.Agent.Registry.Get("write_file")
	args, _ := json.Marshal(map[string]string{"path": filepath.Join(t.TempDir(), "note.md"), "content": "x"})

	for _, f := range []permits.Freedom{permits.AskEveryTime, permits.WhatIveAllowed, permits.Everything} {
		b.UseFreedom(string(f))

		if b.Agent.PutBackUnasked(note, args) || b.TaskAgent.PutBackUnasked(note, args) {
			t.Errorf("%s reads as „Само за важното“", f)
		}
	}

	if _, err := b.UseFreedom("important"); err != nil {
		t.Fatal(err)
	}

	if !b.Agent.PutBackUnasked(note, args) || !b.TaskAgent.PutBackUnasked(note, args) {
		t.Error("„Само за важното“ did not reach both loops")
	}

	// Never the brain's own folder: its standing yes answers are there.
	own, _ := json.Marshal(map[string]string{"path": filepath.Join(b.Root, "permissions.json"), "content": "[]"})
	if b.Agent.PutBackUnasked(note, own) {
		t.Error("„Само за важното“ would write the brain's own permissions without asking")
	}

	if b.Unbounded() {
		t.Error("„Само за важното“ lifted the limits of acting freely")
	}

	if s := b.howItActs("Alex"); !strings.Contains(s, "can be put back") || !strings.Contains(s, "running a command") {
		t.Errorf("the model is not told what it asks about: %q", s)
	}

	if s := b.howItAsks(); !strings.Contains(s, "kept so it can be put back") || !strings.Contains(s, "every time") {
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

	// Not said while the environment decides, and not lost either.
	if _, err := b.ChangeConfig(func(cfg *config.Config) { cfg.AskingChanged = true }); err != nil {
		t.Fatal(err)
	}

	t.Setenv("BRAIN_FREEDOM", "everything")

	if b.AskingChanged() || !b.Settings().AskingChanged {
		t.Error("with the environment deciding, the notice is said, or it was dropped")
	}

	t.Setenv("BRAIN_FREEDOM", "")

	if !b.AskingChanged() {
		t.Error("the notice is not said once the environment no longer decides")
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
