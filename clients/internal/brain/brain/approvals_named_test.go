package brain

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * Finding 1 of review pass 11: a yes is kept for a protected place only when
 * the card named it and, for a link, said where it leads.
 */
func TestAYesIsKeptOnlyForAPlaceTheCardNamed(t *testing.T) {
	b := testBrain(t)

	for _, e := range tools.Extras() {
		if err := b.SetExtra(e.ID, true); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", t.TempDir())
	t.Cleanup(func() { protect.Use(protect.Choices{}) })

	home := t.TempDir()
	project, out := filepath.Join(home, "game"), filepath.Join(home, "game", "out")

	for _, dir := range []string{project, filepath.Join(home, ".ssh"), filepath.Join(home, ".gnupg")} {
		os.MkdirAll(dir, 0o755)
	}

	os.WriteFile(filepath.Join(project, "project.godot"), []byte("[application]\nconfig/name=\"Game\"\n"), 0o644)

	if err := os.Symlink(filepath.Join(home, ".ssh"), out); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	args, _ := json.Marshal(map[string]string{"project": project, "what": "build", "into": "out"})

	held, rule, ask := protect.InArguments(args)
	if !ask {
		t.Fatal("the build is not asked about")
	}

	yes := func(card string) bool {
		t.Helper()

		id, err := b.DB.RecordInvocationIn(0, "game_build", string(args), card, "", string(tools.Mutating))
		if err != nil {
			t.Fatal(err)
		}

		// There is no engine here, so the build itself fails.
		b.Decide(context.Background(), id, true)

		return protect.WasAllowed(held)
	}

	if yes("Build " + project + " into " + out) {
		t.Fatal("a yes to a card that did not say where the link leads was kept")
	}

	card := protect.Explain("Build", held, rule)

	// The link leads elsewhere by the time the yes comes.
	os.Remove(out)
	os.Symlink(filepath.Join(home, ".gnupg"), out)

	if yes(card) {
		t.Fatal("a yes was kept for another place than the one on the card")
	}

	os.Remove(out)
	os.Symlink(filepath.Join(home, ".ssh"), out)

	if !yes(card) {
		t.Error("a yes to a card that said it all was not kept")
	}
}
