package protect

import (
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
	} {
		if _, ask := Ask(path); !ask {
			t.Errorf("%s was not asked about", path)
		}
	}
}
