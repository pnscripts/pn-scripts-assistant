package finder

import (
	"errors"
	"os/user"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/account"
)

/*
 * The note of where the brain is and the index of what was found go
 * through WriteFileAtomic: a test that hands it a path in the account's
 * own settings stops (account.Guard), whatever the path was made from.
 * The folder named holds a NUL, so if the tripwire did not hold the write
 * would fail on the name and nothing would be written.
 */
func TestTheNotesWriterRefusesTheAccountInATest(t *testing.T) {
	listed, err := user.Current()
	if err != nil || listed.HomeDir == "" {
		t.Skip("this system does not say whose account this is")
	}

	path := filepath.Join(listed.HomeDir, ".config", "pn-scripts-assistant", "no\x00such", "last-root.json")

	defer func() {
		r := recover()
		if err, _ := r.(error); !errors.Is(err, account.ErrTheAccounts) {
			t.Errorf("a write into the account's settings was not stopped: %v", r)
		}
	}()

	WriteFileAtomic(path, []byte("{}"), 0o600)
}
