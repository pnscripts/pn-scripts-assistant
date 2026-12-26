//go:build windows

package brain

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/tools"
)

// Review 3 of 2.0.5: the brain's own folder was given to an agent when a
// junction led to it.
func TestAnAgentIsNotGivenTheBrainThroughAJunction(t *testing.T) {
	home := t.TempDir()
	root, plain := filepath.Join(home, "brain"), filepath.Join(home, "plain")

	for at, to := range map[string]string{"b": root, "in": filepath.Join(root, "skills"), "p": plain, "home": home} {
		os.MkdirAll(to, 0o755)
		os.MkdirAll(filepath.Join(home, "links"), 0o755)

		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(home, "links", at), to).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	}

	b := &Brain{Root: root}

	for at, given := range map[string]bool{"b": false, "in": false, "home": false, "p": true} {
		if dir, err := b.agentFolder(filepath.Join(home, "links", at), tools.ReachRead); (err == nil) != given {
			t.Errorf("%s: given %q, %v", at, dir, err)
		}
	}

	if _, err := b.agentFolder(filepath.Join(home, "nope"), tools.ReachRead); err == nil {
		t.Error("a folder that is not there was given")
	}
}
