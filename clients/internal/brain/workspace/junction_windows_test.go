//go:build windows

package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Review 2 of fix/after-2.0.4: Go calls a junction an irregular file and does
// not follow it, and a project's folder took one for a folder of its own.
func TestAJunctionOutOfTheProjectIsNotInIt(t *testing.T) {
	home := t.TempDir()
	project, other := filepath.Join(home, "project"), filepath.Join(home, "other")

	for _, dir := range []string{filepath.Join(project, "own"), filepath.Join(other, "build")} {
		os.MkdirAll(dir, 0o755)
	}

	for at, to := range map[string]string{
		filepath.Join(project, "link"): other, filepath.Join(project, "in"): filepath.Join(project, "own"), filepath.Join(home, "way"): project,
	} {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, to).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	}

	for _, dir := range []string{project, filepath.Join(home, "way")} {
		s := ScopeOf(dir, Config{})

		for path, want := range map[string]bool{
			"link": false, `link\build`: false, `link\not\there`: false, `link\..\x`: true, "own": true, "in": true, `in\new.txt`: true, "new": true, ".": true, "..": false,
		} {
			if got := s.Allows(dir + `\` + path); got != want {
				t.Errorf("%s in %s: inside %v, want %v", path, dir, got, want)
			}
		}
	}
}
