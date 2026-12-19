package office

import (
	"errors"
	"os/user"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/account"
)

/*
 * Every writer of the office folder stops a test that hands it a folder of
 * the account the tests run under (account.Guard), like every other writer
 * of the program. Each is handed a folder whose name holds a NUL, so a
 * writer that does not stop fails on the name and writes nothing.
 */
func TestEveryWriterOfTheOfficeFolderStopsATestInTheAccount(t *testing.T) {
	listed, err := user.Current()
	if err != nil || listed.HomeDir == "" {
		t.Skip("this system does not say whose account this is")
	}

	real := filepath.Join(listed.HomeDir, "Office", "no\x00such")

	for what, write := range map[string]func(){
		"a file written":   func() { _ = WriteFile(real, "office.json", []byte("{}")) },
		"a line added":     func() { _ = AppendFile(real, "audit/s1.jsonl", []byte("x\n")) },
		"a file removed":   func() { _ = RemoveFile(real, "joins/s1.json") },
		"a file cut short": func() { _ = TruncateFile(real, "audit/s1.jsonl", 0) },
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
