//go:build windows

package protect

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

/*
 * A path with no drive letter is asked about by where it leads (review of
 * 2.0.2, G4). Windows reads "\x\y" from the top of the drive it is working
 * on and "C:x" from the folder it is in on that drive; the walk took both
 * for names under the current folder, found nothing there, and a junction on
 * the way was not seen. On a real Windows, with the system's own mklink.
 */
func TestAPathWithNoDriveLetterIsAskedAboutByWhereItLeads(t *testing.T) {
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

	for name, to := range map[string]string{"d": keys, "p": plain} {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(project, name), to).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	}

	os.WriteFile(filepath.Join(keys, "config"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(plain, "notes.txt"), []byte("x"), 0o600)

	t.Chdir(project)

	drive := filepath.VolumeName(project)

	for what, path := range map[string]string{
		"from the top of the drive":             filepath.Join(project, "d", "config")[len(drive):],
		"the same with forward slashes":         filepath.ToSlash(filepath.Join(project, "d", "config")[len(drive):]),
		"from the folder it is in on the drive": drive + `d\config`,
		"a file not made yet":                   drive + `d\authorized_keys`,
	} {
		if what != "a file not made yet" {
			// The path is what the test says it is.
			if got, err := os.ReadFile(path); err != nil || string(got) != "x" {
				t.Fatalf("%s: %q does not lead to the file: %q %v", what, path, got, err)
			}
		}

		if _, ask := Ask(path); !ask {
			t.Errorf("%s was not asked about (%s)", what, path)
		}
	}

	for _, path := range []string{filepath.Join(project, "p", "notes.txt")[len(drive):], drive + `p\notes.txt`} {
		if rule, ask := Ask(path); ask {
			t.Errorf("an ordinary file was asked about as %q (%s)", rule.ID, path)
		}
	}
}
