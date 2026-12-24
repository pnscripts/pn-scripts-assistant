//go:build windows

package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * What is judged is what is started as the administrator (review of 2.0.2,
 * H6): a program found on the PATH is handed over by its whole path. And the
 * question behind it, asked of a real Windows: Start-Process given the name
 * alone, with a batch file of that name in the current folder, starts the
 * .exe on the PATH.
 */
func TestTheAdministratorIsGivenTheProgramThatWasFound(t *testing.T) {
	here, onPath := t.TempDir(), t.TempDir()

	// hostname.exe refuses a word (it ends with 1); the batch file ends with 7.
	raw, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "hostname.exe"))
	if err != nil {
		t.Fatal(err)
	}

	program := filepath.Join(onPath, "pnprobe.exe")

	os.WriteFile(program, raw, 0o755)

	t.Setenv("PATH", onPath+string(os.PathListSeparator)+os.Getenv("PATH"))

	argv, err := RunAsAdmin{}.elevatedOn("windows", []string{"pnprobe", "a & b"})
	if err != nil {
		t.Fatal(err)
	}

	if line := argv[len(argv)-1]; !strings.Contains(line, "-FilePath '"+program+"'") {
		t.Errorf("the administrator is given %s", line)
	}

	os.WriteFile(filepath.Join(here, "pnprobe.cmd"), []byte("@exit 7\r\n"), 0o755)
	t.Chdir(here)

	out, _ := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		"$p = Start-Process -FilePath 'pnprobe' -ArgumentList @('a') -NoNewWindow -Wait -PassThru; 'ended with ' + $p.ExitCode").CombinedOutput()

	if !strings.Contains(string(out), "ended with 1") {
		t.Errorf("Start-Process did not take the program on the PATH: %q", out)
	}
}
