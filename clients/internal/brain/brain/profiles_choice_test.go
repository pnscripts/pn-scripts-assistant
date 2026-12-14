package brain

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Profiles (1.6.0): a profile switches its groups on at once, without a
 * restart, and keeps them on after one; leaving it switches them off
 * again; and a group that is off is refused on every path exactly as in
 * 1.5.0, whichever profiles are chosen.
 */
func TestAProfileSwitchesItsGroupsOnAtOnceAndAfterARestart(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "brain.sqlite")
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))

	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	b := New(db, config.Default(), root, path, quiet)

	if b.Agent.Registry.IsOffered("vat_summary") || !b.Agent.OffLimits("vat_summary") {
		t.Fatal("books are on before any profile was chosen")
	}

	// Two of the tools below look names up on the web, which a new brain
	// keeps off (private, ADR 0011): this test is about profiles, so the
	// web is allowed here.
	if _, err := b.UsePrivacy("research"); err != nil {
		t.Fatal(err)
	}

	if err := b.SetProfiles([]string{"office", "no-such-profile"}); err == nil {
		t.Error("a profile nobody has was accepted")
	}

	if b.ProfilesNow().Answered {
		t.Error("a refused choice counted as an answer")
	}

	if err := b.SetProfiles([]string{"smallbiz", "writing"}); err != nil {
		t.Fatal(err)
	}

	for _, tool := range []string{"vat_summary", "record_invoice", "check_name", "audit_originality"} {
		if !b.Agent.Registry.IsOffered(tool) || b.Agent.OffLimits(tool) {
			t.Errorf("%s is not offered after its profile was chosen", tool)
		}
	}

	// Only theirs: no profile chosen gives the computer, the browser or root.
	for _, tool := range []string{"click", "drive_browser", "run_as_admin", "hire_agent", "lesson"} {
		if b.Agent.Registry.IsOffered(tool) || !b.Agent.OffLimits(tool) {
			t.Errorf("%s is offered or may run, and no chosen profile gives it", tool)
		}
	}

	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(cfg.Profiles, []string{"smallbiz", "writing"}) || !cfg.ProfilesChosen || len(cfg.Extras) != 0 {
		t.Fatalf("the settings file holds profiles %v (answered %v), on by hand %v", cfg.Profiles, cfg.ProfilesChosen, cfg.Extras)
	}

	again := New(db, cfg, root, path, quiet)

	if !again.Agent.Registry.IsOffered("vat_summary") || again.Agent.Registry.IsOffered("click") {
		t.Error("after a restart the profile's group is off, or another is on")
	}

	// Leaving the profile switches its group off again, at once.
	if err := again.SetProfiles([]string{"office"}); err != nil {
		t.Fatal(err)
	}

	for _, tool := range []string{"vat_summary", "check_name"} {
		if again.Agent.Registry.IsOffered(tool) || !again.Agent.OffLimits(tool) {
			t.Errorf("%s stays on after the profiles that gave it were left", tool)
		}
	}

	// "Later" is an answer: nothing chosen, and not asked again.
	if err := again.SetProfiles(nil); err != nil {
		t.Fatal(err)
	}

	if now := again.ProfilesNow(); !now.Answered || len(now.Chosen) != 0 {
		t.Errorf("after choosing later: %+v", now)
	}
}

/*
 * The person's own switch wins both ways, and a group switched off by hand
 * is refused through every door 1.5.0 refused it through: the model's
 * list, the gate, and the sentences answered before the model.
 */
func TestASwitchByHandWinsOverEveryProfile(t *testing.T) {
	b := quietBrain(t)
	b.Cfg.Confine = false

	if err := b.SetProfiles([]string{"developer"}); err != nil {
		t.Fatal(err)
	}

	if !b.Agent.Registry.IsOffered("hire_agent") || b.Agent.OffLimits("start_project") {
		t.Fatal("the developer profile did not switch development on")
	}

	if err := b.SetExtra("development", false); err != nil {
		t.Fatal(err)
	}

	// A second profile that also gives it does not bring it back.
	if err := b.SetProfiles([]string{"developer", "games", "all"}); err != nil {
		t.Fatal(err)
	}

	for _, tool := range []string{"hire_agent", "confirm_hire", "start_project", "game_build"} {
		if b.Agent.Registry.IsOffered(tool) || !b.Agent.OffLimits(tool) {
			t.Errorf("%s is offered or may run after it was switched off by hand", tool)
		}
	}

	conv, _ := b.DB.NewConversation("off by hand")

	reply, pending, handled := b.handleOrganising(context.Background(), conv, "Hire an electrician to help me plan this installation")
	if !handled || len(pending) != 0 || !strings.Contains(reply, "switched off") {
		t.Errorf("a hire with the group off by hand: handled %v, pending %+v, %q", handled, pending, reply)
	}

	if waiting, _ := b.DB.PendingInvocations(); len(waiting) != 0 {
		t.Errorf("%d approvals were recorded with the group off by hand", len(waiting))
	}

	// Everything gives every other group a profile gives, and never these.
	for _, tool := range []string{"drive_browser", "run_as_admin"} {
		if b.Agent.Registry.IsOffered(tool) || !b.Agent.OffLimits(tool) {
			t.Errorf("everything gave %s", tool)
		}
	}

	if !b.Agent.Registry.IsOffered("lesson") || !b.Agent.Registry.IsOffered("click") {
		t.Error("everything did not give what its profiles give")
	}

	// And on by hand stays on when no profile gives it.
	if err := b.SetExtra("admin", true); err != nil {
		t.Fatal(err)
	}

	if err := b.SetProfiles([]string{"office"}); err != nil {
		t.Fatal(err)
	}

	if !b.Agent.Registry.IsOffered("run_as_admin") {
		t.Error("a group switched on by hand went off with a change of profile")
	}

	// Switched on again by hand, it is the person's on, not off any more.
	if err := b.SetExtra("development", true); err != nil {
		t.Fatal(err)
	}

	if b.Agent.OffLimits("hire_agent") {
		t.Error("switched on by hand after off by hand, and still refused")
	}

	states := map[string]ExtraState{}
	for _, s := range b.ExtrasNow() {
		states[s.ID] = s
	}

	if s := states["development"]; !s.On || s.ByHand != "on" || len(s.From) != 0 {
		t.Errorf("development: %+v", s)
	}

	if s := states["books"]; s.On || s.ByHand != "" {
		t.Errorf("books with only office chosen: %+v", s)
	}

	if b.Cfg.ExtrasOff != nil && len(b.Cfg.ExtrasOff) != 0 {
		t.Errorf("a group is both on and off by hand: %v", b.Cfg.ExtrasOff)
	}
}

// The chosen profiles' skills are the ones offered first, by the names
// they are asked for; everything prefers none over another.
func TestTheChosenProfilesSkillsArePreferred(t *testing.T) {
	b := quietBrain(t)

	if b.preferredSkill("assessment_rubrics") {
		t.Fatal("a skill is preferred with no profile chosen")
	}

	if err := b.SetProfiles([]string{"teacher", "3d"}); err != nil {
		t.Fatal(err)
	}

	// game-ready-3d-export lives in the folder 3d-export-for-games.
	for _, name := range []string{"assessment_rubrics", "parent_teacher_communication", "lesson_planning", "game_ready_3d_export", "print_ready_3d_models"} {
		if !b.preferredSkill(name) {
			t.Errorf("%s is not preferred with teacher and 3D chosen", name)
		}
	}

	if b.preferredSkill("bg_vat_basics") {
		t.Error("a skill of a profile not chosen is preferred")
	}

	if b.Agent.Prefer == nil || !b.Agent.Prefer("lesson_planning") {
		t.Error("the agent is not told which skills are preferred")
	}

	if err := b.SetProfiles([]string{"all"}); err != nil {
		t.Fatal(err)
	}

	if b.preferredSkill("lesson_planning") {
		t.Error("everything prefers one skill over the others")
	}
}

// Switching a group back to what the profiles give writes nothing down:
// it follows the profiles again.
func TestASwitchBackToWhatTheProfilesGiveFollowsThemAgain(t *testing.T) {
	b := quietBrain(t)

	if err := b.SetProfiles([]string{"smallbiz"}); err != nil {
		t.Fatal(err)
	}

	if err := b.SetExtra("books", false); err != nil {
		t.Fatal(err)
	}

	if !b.Agent.OffLimits("vat_summary") || strings.Join(b.Cfg.ExtrasOff, ",") != "books" {
		t.Fatalf("off by hand: refused %v, off %v", b.Agent.OffLimits("vat_summary"), b.Cfg.ExtrasOff)
	}

	if err := b.SetExtra("books", true); err != nil {
		t.Fatal(err)
	}

	if b.Agent.OffLimits("vat_summary") || len(b.Cfg.ExtrasOff) != 0 || len(b.Cfg.Extras) != 0 {
		t.Fatalf("back on: refused %v, on %v, off %v", b.Agent.OffLimits("vat_summary"), b.Cfg.Extras, b.Cfg.ExtrasOff)
	}

	// Following again: leaving the profile switches it off.
	if err := b.SetProfiles([]string{"office"}); err != nil {
		t.Fatal(err)
	}

	if !b.Agent.OffLimits("vat_summary") {
		t.Error("a group that follows the profiles stayed on after its profile was left")
	}
}
