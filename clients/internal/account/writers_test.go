package account_test

import (
	"errors"
	"os/user"
	"path/filepath"
	"testing"
	"time"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/copies"
	"pn-scripts-assistant/internal/brain/inroot"
	"pn-scripts-assistant/internal/brain/machinecare"
	"pn-scripts-assistant/internal/brain/paths"
)

/*
 * Review 8.4: every writer of a brain's own files and of the notes of
 * where it is stops a test that hands it a folder of the account's real
 * home (account.Guard): the marker of a brain made or chosen, a copy's
 * marker and list, the settings and the file that says when a brain was
 * born, a copy of the settings, the note of a session, a folder made in a
 * brain. Each is handed a folder whose name holds a NUL, so a writer that
 * does not stop fails on the name and writes nothing.
 */
func TestEveryWriterOfABrainStopsATestInTheAccount(t *testing.T) {
	listed, err := user.Current()
	if err != nil || listed.HomeDir == "" {
		t.Skip("this system does not say whose account this is")
	}

	real := filepath.Join(listed.HomeDir, "Brains", "no\x00such")

	for what, write := range map[string]func(){
		"a brain made":           func() { paths.Create(real) },
		"a copy used":            func() { copies.Use(real) },
		"a place for copies":     func() { copies.Keep(real, filepath.Join(t.TempDir(), "copy")) },
		"the settings":           func() { config.Default().Save(real) },
		"a brain's birth":        func() { config.WriteBorn(real, "new") },
		"a brain's birth anew":   func() { config.WriteBornAnew(real) },
		"a copy of the settings": func() { config.KeepACopy(real, "a test") },
		"a session begun":        func() { machinecare.Begin(real, time.Now()) },
		"a session ended":        func() { machinecare.End(real, time.Now()) },
		"a folder in a brain":    func() { inroot.MkdirAll(real, filepath.Join(real, "skills"), 0o700) },
		"a ghost folded in":      func() { inroot.FoldIn(filepath.Join(t.TempDir(), "ghost"), real, nil, time.Now()) },
	} {
		func() {
			defer func() {
				r := recover()
				if err, _ := r.(error); !errors.Is(err, account.ErrTheAccounts) {
					t.Errorf("%s in the account's home was not stopped: %v", what, r)
				}
			}()

			write()
		}()
	}
}
