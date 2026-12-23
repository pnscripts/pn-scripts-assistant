package tools

import (
	"strings"
	"testing"
)

/*
 * A batch file is not started as the administrator with a word cmd.exe
 * acts on (review of 2.0.2, pass 1). This start does not go through the
 * place every other command goes through: on Windows the words are handed
 * to Start-Process, which gives a .bat or .cmd its words as they are, and
 * cmd.exe reads them with the administrator's rights.
 */
func TestABatchFileIsNotStartedAsTheAdministratorWithWordsCmdActsOn(t *testing.T) {
	for _, argv := range [][]string{
		{`C:\tools\fix.cmd`, `a" & calc.exe & "`},
		{`C:\tools\fix.bat`, "100%"},
		{`C:\tools\fix.CMD`, "one\ntwo"},
		{`C:\tools\fix.cmd.`, "plain"},
	} {
		if got, err := (RunAsAdmin{}).elevatedOn("windows", argv); err == nil {
			t.Errorf("%q would be started as the administrator: %q", argv, got)
		}
	}

	// Ordinary words, and any words for a program that is not a batch
	// file, are handed on as before.
	for _, argv := range [][]string{
		{`C:\tools\fix.cmd`, "--all", "plain"},
		{`C:\Windows\System32\netsh.exe`, "advfirewall", `name="a & b"`},
	} {
		got, err := (RunAsAdmin{}).elevatedOn("windows", argv)

		if err != nil || len(got) == 0 || !strings.Contains(got[len(got)-1], "-Verb RunAs") {
			t.Errorf("%q was not handed to the system's own asker: %q %v", argv, got, err)
		}
	}
}
