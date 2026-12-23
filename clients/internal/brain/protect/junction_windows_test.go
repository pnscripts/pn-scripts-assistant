//go:build windows

package protect

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

/*
 * A junction is asked about by where it leads (review of 2.0.2, pass 2).
 *
 * On Windows anybody may make a junction, with no right a symbolic link
 * needs, and Go reports one as an irregular file, not as a link: a
 * junction in a project to the SSH folder was a plain folder by every
 * rule. Made here with the system's own mklink, on a real Windows.
 */
func TestAJunctionIsAskedAboutByWhereItLeads(t *testing.T) {
	fresh(t)

	home := t.TempDir()
	project := filepath.Join(home, "project")
	keys := filepath.Join(home, ".ssh")
	plain := filepath.Join(home, "plain")

	for _, dir := range []string{project, keys, plain} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	os.WriteFile(filepath.Join(keys, "config"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(plain, "notes.txt"), []byte("x"), 0o600)

	junction := func(name, to string) string {
		t.Helper()

		at := filepath.Join(project, name)

		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, to).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J %s %s: %v: %s", at, to, err, out)
		}

		return at
	}

	d := junction("d", keys)

	// The junction is what the test says it is: a file reached through it
	// is the file in the SSH folder.
	if got, err := os.ReadFile(filepath.Join(d, "config")); err != nil || string(got) != "x" {
		t.Fatalf("the junction does not lead to the folder: %q %v", got, err)
	}

	for what, path := range map[string]string{
		"a file through a junction to the SSH folder":   filepath.Join(d, "config"),
		"a file not made yet through the same junction": filepath.Join(d, "authorized_keys"),
		"the junction itself":                           d,
	} {
		if _, ask := Ask(path); !ask {
			t.Errorf("%s was not asked about (%s)", what, path)
		}
	}

	p := junction("p", plain)

	for what, path := range map[string]string{
		"a file through a junction to an ordinary folder": filepath.Join(p, "notes.txt"),
		"a junction to an ordinary folder":                p,
	} {
		if rule, ask := Ask(path); ask {
			t.Errorf("%s was asked about as %q (%s)", what, rule.ID, path)
		}
	}
}
