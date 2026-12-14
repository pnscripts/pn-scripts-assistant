package store

import (
	"errors"
	"os/user"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/account"
)

/*
 * A brain, and the journal kept beside it while its drive is away, are
 * not opened for writing by a test in the account's home or on a drive
 * plugged into the computer (account.Guard). The folder named holds a
 * NUL, so a tripwire that did not hold would fail on the name and make
 * nothing.
 */
func TestABrainIsNotOpenedInTheAccountByATest(t *testing.T) {
	listed, err := user.Current()
	if err != nil || listed.HomeDir == "" {
		t.Skip("this system does not say whose account this is")
	}

	dir := filepath.Join(listed.HomeDir, ".local", "share", "pn-scripts-assistant", "no\x00such")

	for what, open := range map[string]func() error{
		"the brain":   func() error { _, err := Open(filepath.Join(dir, "brain.sqlite")); return err },
		"the journal": func() error { _, err := OpenJournal(filepath.Join(dir, "journal")); return err },
	} {
		func() {
			defer func() {
				r := recover()
				if err, _ := r.(error); !errors.Is(err, account.ErrTheAccounts) {
					t.Errorf("%s was opened in the account's own folder: %v", what, r)
				}
			}()

			open()
		}()
	}
}
