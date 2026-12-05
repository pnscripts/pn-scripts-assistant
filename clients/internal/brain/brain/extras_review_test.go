package brain

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/skills"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * What the review of 1.5.0 found: three ways to a group that is switched
 * off which did not go through the model's list, and a first start that
 * could leave a group off for good.
 */

/*
 * "Hire an electrician" and "build me a game" are answered before the
 * model, and put confirm_hire and start_project in front of their owner.
 * With the group off they propose nothing, record nothing, and say where
 * the group is switched on; a "yes" then confirms nothing.
 */
func TestAskingForAHireOrAProjectWithTheGroupOffStartsNothing(t *testing.T) {
	b := quietBrain(t)

	// Under "everything allowed" an approval recorded here would be
	// carried out at once: the case in which this mattered most.
	b.Cfg.Confine = false

	conv, _ := b.DB.NewConversation("off")

	for _, said := range []string{
		"Hire an electrician to help me plan this installation",
		"Make me a Tetris game",
	} {
		reply, pending, handled := b.handleOrganising(context.Background(), conv, said)

		if !handled || len(pending) != 0 {
			t.Fatalf("%q: handled %v, pending %+v", said, handled, pending)
		}

		if !strings.Contains(reply, "switched off") || !strings.Contains(reply, "More tools") {
			t.Errorf("%q was answered %q, which does not say where it is switched on", said, reply)
		}
	}

	/*
	 * And what is not a hire or a game is left to the model: the project
	 * sentence and its kind words are loose, and on a new installation the
	 * group is off, so these must not end at a switch nobody asked about.
	 */
	for _, said := range []string{
		"Write a short book review of Dune",
		"Write a letter to the construction company",
		"Start the api server",
		"Create a website bookmark folder",
		"What is the weather like?",
	} {
		if reply, pending, handled := b.handleOrganising(context.Background(), conv, said); handled || len(pending) != 0 {
			t.Errorf("%q was taken for a project with the group off: %q", said, reply)
		}
	}

	// Nothing was proposed, so there is nothing a yes could confirm.
	for _, said := range []string{"yes, start it", "permanent", "just for this task", "yes"} {
		reply, pending, handled := b.handleOrganising(context.Background(), conv, said)

		if handled || len(pending) != 0 || reply != "" {
			t.Errorf("%q: handled %v, pending %+v, %q", said, handled, pending, reply)
		}
	}

	if waiting, _ := b.DB.PendingInvocations(); len(waiting) != 0 {
		t.Errorf("%d approvals were recorded with the group off", len(waiting))
	}

	if proposals, err := b.DB.OpenProposal(conv, store.ProposeProject, HowLongAQuestionStaysOpen); err != nil || proposals != nil {
		t.Errorf("a project was proposed with the group off: %+v (%v)", proposals, err)
	}

	// In Bulgarian for a brain that speaks it.
	b.Cfg.Language = "bg"

	reply, _, _ := b.handleOrganising(context.Background(), conv, "Hire a translator")
	if !strings.Contains(reply, "Още инструменти") || strings.Contains(reply, "switched off") {
		t.Errorf("the Bulgarian answer is %q", reply)
	}
}

// A proposal made while the group was on is not confirmed by a "yes" said
// after it was switched off.
func TestAYesDoesNotConfirmAProposalOnceItsGroupIsOff(t *testing.T) {
	b := organisingBrain(t)
	b.Cfg.Confine = true

	conv, _ := b.DB.NewConversation("then off")

	if _, _, handled := b.handleOrganising(context.Background(), conv, "Hire an electrician to help me plan this installation"); !handled {
		t.Fatal("the hire was not proposed with the group on")
	}

	if err := b.SetExtra("development", false); err != nil {
		t.Fatal(err)
	}

	for _, said := range []string{"permanent", "just for this task", "yes"} {
		if reply, pending, handled := b.handleOrganising(context.Background(), conv, said); handled || len(pending) != 0 {
			t.Errorf("%q after switching off: handled %v, pending %+v, %q", said, handled, pending, reply)
		}
	}

	if waiting, _ := b.DB.PendingInvocations(); len(waiting) != 0 {
		t.Errorf("%d approvals were recorded after the group was switched off", len(waiting))
	}
}

/*
 * A yes given after the group was switched off runs nothing.
 *
 * The card was put up while "computer" was on. Its owner switches the group
 * off and then presses yes (or says "approve everything", or the quiet
 * hours answer it): the click does not happen, and the card says why.
 */
func TestAYesAfterItsGroupWasSwitchedOffRunsNothing(t *testing.T) {
	b := quietBrain(t)

	if err := b.SetExtra("computer", true); err != nil {
		t.Fatal(err)
	}

	// A stand-in xdotool on the path that writes down that it was run.
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")

	if err := os.WriteFile(filepath.Join(dir, "xdotool"), []byte("#!/bin/sh\necho run >> "+ran+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	t.Setenv("DISPLAY", ":never-a-real-display")

	conv, _ := b.DB.NewConversation("click")

	pending, err := b.askToApprove(conv, "click", []byte(`{"x":40,"y":60,"what":"Delete everything"}`))
	if err != nil || len(pending) != 1 {
		t.Fatalf("the card was not put up: %+v, %v", pending, err)
	}

	if err := b.SetExtra("computer", false); err != nil {
		t.Fatal(err)
	}

	done, err := b.Decide(context.Background(), pending[0].ID, true)
	if err == nil || done.Status != store.InvocationFailed {
		t.Fatalf("the yes was carried out: %+v, %v", done, err)
	}

	if !strings.Contains(done.Result, "switched off") {
		t.Errorf("the card says %q, and not that it was switched off", done.Result)
	}

	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the pointer program was run for a tool that is switched off")
	}

	// Switched on again and asked again, it is what it always was.
	if err := b.SetExtra("computer", true); err != nil {
		t.Fatal(err)
	}

	again, err := b.askToApprove(conv, "click", []byte(`{"x":40,"y":60,"what":"Save"}`))
	if err != nil {
		t.Fatal(err)
	}

	if done, err := b.Decide(context.Background(), again[0].ID, true); err != nil || done.Status == store.InvocationFailed {
		t.Fatalf("a yes with the group on did not run: %+v, %v", done, err)
	}

	if _, err := os.Stat(ran); err != nil {
		t.Error("the click approved with the group on did not happen")
	}
}

/*
 * A first start that cannot save the settings tries again at the next one.
 *
 * The step used to be written down as done before the group was switched
 * on, so one settings file that could not be written left somebody's group
 * off for good, with a line in a log nobody reads.
 */
func TestAFirstStartThatCannotSaveKeepsTheGroupsAtTheNextOne(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "brain.sqlite")
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))

	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	if _, err := db.AddDeed(store.Deed{Tool: "vat_summary", Summary: "A month of VAT", Outcome: "done"}); err != nil {
		t.Fatal(err)
	}

	// The settings file cannot be written: something else is in its place.
	if err := os.MkdirAll(filepath.Join(config.Path(root), "in the way"), 0o755); err != nil {
		t.Fatal(err)
	}

	first := New(db, config.Default(), root, path, quiet)

	if len(first.Cfg.Extras) != 0 {
		t.Fatalf("the group is on although it could not be saved: %v", first.Cfg.Extras)
	}

	if done, err := db.ChoreDone(keptTheGroupsInUse); err != nil || done {
		t.Fatalf("the step is written down as done although nothing was kept (%v, %v)", done, err)
	}

	// The file can be written again; the next start keeps the group.
	if err := os.RemoveAll(config.Path(root)); err != nil {
		t.Fatal(err)
	}

	second := New(db, config.Default(), root, path, quiet)

	if strings.Join(second.Cfg.Extras, ",") != "books" {
		t.Fatalf("the next start has %v on, want books", second.Cfg.Extras)
	}

	if done, _ := db.ChoreDone(keptTheGroupsInUse); !done {
		t.Error("the step is not written down as done after it was done")
	}
}

// A skill saved under a name that is now a merged tool's is refused where
// its owner is looking, on the Skills page, and not only in a log.
func TestSavingASkillUnderAMergedNameSaysSo(t *testing.T) {
	b := quietBrain(t)

	for _, name := range []string{"remind", "install", "teach", "calendar_read"} {
		err := b.SaveSkill(skills.Skill{Name: name, When: "when asked", How: "the steps, in full"})
		if err == nil || !strings.Contains(err.Error(), "built-in tool") {
			t.Errorf("a skill called %s was saved: %v", name, err)
		}
	}

	if err := b.SaveSkill(skills.Skill{Name: "invoicing_here", When: "when I send an invoice", How: "the steps, in full"}); err != nil {
		t.Errorf("an ordinary skill could not be saved: %v", err)
	}
}
