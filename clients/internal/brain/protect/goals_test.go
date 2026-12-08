package protect

import (
	"os"
	"path/filepath"
	"testing"
)

/*
 * The goals folder inside the brain's own folder is where goal mode makes
 * each goal's work (1.6.0, ADR 0009): a file a goal writes there is the
 * work, not the brain's secrets, and on a brain that asks it was asked
 * about file by file. Everything else in the brain's folder still is, and
 * so is a key file in a goal's folder, or a way back out of it.
 */
func TestTheGoalsFolderIsTheWorkNotTheBrainsSecrets(t *testing.T) {
	root := fresh(t)

	for _, path := range []string{
		filepath.Join(root, "goals", "1-space-strategy-game", "DESIGN.md"),
		filepath.Join(root, "goals", "1-space-strategy-game", "src", "main.js"),
		// What its checks write as evidence is the work too (review pass 2).
		filepath.Join(root, "goals", "1-space-strategy-game", ".pn-assistant", "evidence", "shot.png"),
	} {
		if _, ask := Ask(path); ask {
			t.Errorf("%s in a goal's folder was asked about", path)
		}
	}

	for _, path := range []string{
		filepath.Join(root, "goals-old", "x.txt"),
		filepath.Join(root, "goals"),
		filepath.Join(root, "goals", "1-game", ".env"),
		filepath.Join(root, "goals", "1-game", ".ssh", "id_rsa"),
		root + "/goals/../vault.json",
		root + "/goals/1-game/../../brain.sqlite",
		root + "/goals/1-game/../../permissions.json",
		// A goal's own project settings (its folders, its integrations) and
		// what its turns load: the review of this change.
		filepath.Join(root, "goals", "1-game", ".pn-assistant", "project.json"),
		filepath.Join(root, "goals", "1-game", ".pn-assistant"),
		filepath.Join(root, "goals", "1-game", ".pn-assistant", "skills", "x", "SKILL.md"),
		filepath.Join(root, "knowledge", ".pn-assistant", "project.json"),
		filepath.Join(root, "goals", "1-game", ".pn-assistant", "evidence", "..", "project.json"),
		filepath.Join(root, "goals", "1-game", ".pn-assistant", "evidence", "x", ".pn-assistant", "project.json"),
	} {
		if _, ask := Ask(path); !ask {
			t.Errorf("%s was not asked about", path)
		}
	}
}

/*
 * A link in a goal's folder (or the knowledge folder) is judged by where it
 * goes: one that leads back into the brain's own folder is asked about like
 * the file it opens (review of this change). The goal writes its own folder,
 * so it could make such a link with a command and read through it.
 */
func TestALinkOutOfTheGoalsFolderIsAskedAbout(t *testing.T) {
	root := fresh(t)

	for _, dir := range []string{filepath.Join(root, "goals", "1-game"), filepath.Join(root, "knowledge")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	os.WriteFile(filepath.Join(root, "permissions.json"), []byte("{}"), 0o600)
	os.WriteFile(filepath.Join(root, "goals", "1-game", "DESIGN.md"), []byte("x"), 0o600)

	for link, to := range map[string]string{
		filepath.Join(root, "goals", "1-game", "notes.txt"):    filepath.Join(root, "permissions.json"),
		filepath.Join(root, "goals", "1-game", "up"):           root,
		filepath.Join(root, "knowledge", "settings.txt"):       filepath.Join(root, "permissions.json"),
		filepath.Join(root, "goals", "1-game", "design-again"): filepath.Join(root, "goals", "1-game", "DESIGN.md"),
	} {
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
	}

	for _, path := range []string{
		filepath.Join(root, "goals", "1-game", "notes.txt"),
		filepath.Join(root, "goals", "1-game", "up", "brain.sqlite"),
		filepath.Join(root, "goals", "1-game", "up", "vault.json"),
		filepath.Join(root, "knowledge", "settings.txt"),
	} {
		if _, ask := Ask(path); !ask {
			t.Errorf("%s leads into the brain's folder and was not asked about", path)
		}
	}

	if _, ask := Ask(filepath.Join(root, "goals", "1-game", "design-again")); ask {
		t.Error("a link from a goal's file to another of its files was asked about")
	}
}

// The brain's folder reached through a link to it is still its own folder.
func TestTheBrainsFolderThroughALinkIsStillItsOwn(t *testing.T) {
	real := t.TempDir()
	linked := filepath.Join(t.TempDir(), "brain")

	if err := os.Symlink(real, linked); err != nil {
		t.Fatal(err)
	}

	Use(Choices{})
	OwnFolder(linked)

	t.Cleanup(func() { OwnFolder("") })

	os.MkdirAll(filepath.Join(real, "goals", "1-game"), 0o755)
	os.WriteFile(filepath.Join(real, "permissions.json"), []byte("{}"), 0o600)
	os.Symlink(filepath.Join(real, "permissions.json"), filepath.Join(real, "goals", "1-game", "notes.txt"))

	if _, ask := Ask(filepath.Join(linked, "goals", "1-game", "notes.txt")); !ask {
		t.Error("a link to the brain's settings, through the linked brain folder, was not asked about")
	}

	if _, ask := Ask(filepath.Join(real, "permissions.json")); !ask {
		t.Error("the brain's settings by their real path were not asked about")
	}
}
