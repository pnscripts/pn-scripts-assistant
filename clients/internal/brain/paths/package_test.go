package paths

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/account"
)

// A copy from the Microsoft Store puts no brain under AppData, whichever way
// it is asked: Windows would delete it with the program.
func TestTheStoresCopyPutsNoBrainUnderAppData(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	private := filepath.Join(home, "AppData", "Local", "Brain")

	brain, err := Create(filepath.Join(home, "Brain"))
	if err != nil {
		t.Fatal(err)
	}

	defer account.PretendPackaged(true)()

	if _, err := Move(brain, private, false, nil, nil); !errors.Is(err, account.ErrGoesWithThePackage) {
		t.Errorf("moved there: %v", err)
	}

	if _, err := Choose(private); !errors.Is(err, account.ErrGoesWithThePackage) {
		t.Errorf("begun there: %v", err)
	}

	if _, err := os.Stat(private); err == nil {
		t.Error("the folder was made")
	}

	if _, err := os.Stat(filepath.Join(brain.Path, Marker)); err != nil {
		t.Error("the brain is gone from its place")
	}
}
