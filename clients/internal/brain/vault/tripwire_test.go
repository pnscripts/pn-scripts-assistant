package vault

import (
	"errors"
	"os/user"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/account"
)

// The settings writer stops a test that hands it the account's own
// settings folder (see finder's TestTheNotesWriterRefusesTheAccountInATest).
func TestTheSettingsWriterRefusesTheAccountInATest(t *testing.T) {
	listed, err := user.Current()
	if err != nil || listed.HomeDir == "" {
		t.Skip("this system does not say whose account this is")
	}

	path := filepath.Join(listed.HomeDir, ".config", "pn-scripts-assistant", "no\x00such", "brain.conf")

	defer func() {
		r := recover()
		if err, _ := r.(error); !errors.Is(err, account.ErrTheAccounts) {
			t.Errorf("a write into the account's settings was not stopped: %v", r)
		}
	}()

	WriteAtomic(path, []byte("x=1\n"), 0o600)
}
