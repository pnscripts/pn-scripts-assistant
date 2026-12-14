package machinecare

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

/*
 * Review 7.1: the brain moved while the program ran, and the session's
 * closing note was written into whatever stood at the old place (a folder
 * made again there), keeping a ghost of the brain. The note is written
 * only where the brain is: beside its marker.
 */
func TestTheClosingNoteGoesOnlyWhereTheBrainIs(t *testing.T) {
	root := t.TempDir()

	if err := End(root, time.Now()); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(root, SessionName)); err == nil {
		t.Error("a closing note was written where there is no brain")
	}

	if err := os.WriteFile(filepath.Join(root, ".brain-root.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := End(root, time.Now()); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(root, SessionName)); err != nil {
		t.Error("the brain's own closing note was not written")
	}
}
