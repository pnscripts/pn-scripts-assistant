//go:build windows

package brain

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/business/seat"
)

/*
 * Review 3 of 2.0.5: an office folder that is a junction to the brain was taken
 * for a folder of its own. Asked here and not in seat, whose packages start no
 * program: the junction is made with mklink.
 */
func TestTheOfficeFolderIsNotTheBrainThroughAJunction(t *testing.T) {
	home := t.TempDir()
	root, plain := filepath.Join(home, "brain"), filepath.Join(home, "plain")

	for at, to := range map[string]string{"b": root, "in": filepath.Join(root, "office"), "p": plain, "up": home} {
		os.MkdirAll(to, 0o755)
		os.MkdirAll(filepath.Join(home, "links"), 0o755)

		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(home, "links", at), to).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	}

	k := newOffice(root, nil)

	for at, refused := range map[string]bool{"b": true, "in": true, `b\new`: true, "up": true, "p": false, `p\new`: false} {
		if _, err := k.Look(filepath.Join(home, "links", at)); (seat.Why(err) == seat.FolderBad) != refused {
			t.Errorf("%s: %v, want it refused as no folder for an office: %v", at, err, refused)
		}
	}
}
