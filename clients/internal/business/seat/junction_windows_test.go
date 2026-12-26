//go:build windows

package seat

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Review 3 of 2.0.5: an office folder that is a junction to the brain was taken
// for a folder of its own.
func TestTheOfficeFolderIsNotTheBrainThroughAJunction(t *testing.T) {
	home := t.TempDir()
	root, plain := filepath.Join(home, "brain"), filepath.Join(home, "plain")

	for at, to := range map[string]string{"b": root, "in": filepath.Join(root, "office"), "p": plain} {
		os.MkdirAll(to, 0o755)
		os.MkdirAll(filepath.Join(home, "links"), 0o755)

		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(home, "links", at), to).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	}

	k := &Keeper{Root: root}

	for at, taken := range map[string]bool{"b": false, "in": false, `b\new`: false, "p": true, `p\new`: true} {
		if _, err := k.cleanFolder(filepath.Join(home, "links", at)); (err == nil) != taken {
			t.Errorf("%s: %v, want taken %v", at, err, taken)
		}
	}

	if got, want := whereReally(filepath.Join(home, "links", "p")), whereReally(plain); got != want || got == "" {
		t.Errorf("the junction is at %q, the folder at %q", got, want)
	}

	if got := whereReally(filepath.Join(home, "nope")); got != "" {
		t.Errorf("a folder that is not there is at %q", got)
	}
}
