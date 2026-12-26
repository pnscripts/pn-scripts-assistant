//go:build windows

package tools

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Review 3 of 2.0.5: a write through a junction was judged by its name, and
// what lands in the Startup folder is run at the next start.
func TestAWriteThroughAJunctionIsJudgedByWhereItLands(t *testing.T) {
	home := t.TempDir()
	startup, plain, root := filepath.Join(home, "Start Menu", "Programs", "Startup"), filepath.Join(home, "plain"), filepath.Join(home, "brain")

	for at, to := range map[string]string{"s": startup, "p": plain, "b": root, "up": filepath.Dir(startup)} {
		os.MkdirAll(to, 0o755)
		os.MkdirAll(filepath.Join(home, "project"), 0o755)

		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(home, "project", at), to).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	}

	for path, free := range map[string]bool{
		`s\x.bat`: false, `s\new\x.bat`: false, `up\Startup\x.bat`: false, `b\brain.conf`: false, `p\x.txt`: true, `x.txt`: true,
	} {
		raw, _ := json.Marshal(map[string]string{"path": filepath.Join(home, "project", path), "content": "x"})

		if got := PutBackFreely(WriteFile{}, raw, root); got != free {
			t.Errorf("%s: written freely %v, want %v", path, got, free)
		}
	}
}
