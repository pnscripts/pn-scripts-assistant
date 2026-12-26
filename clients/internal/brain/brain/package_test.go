package brain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/account"
)

// Another program is given the name Windows keeps for a copy from the Store,
// not its folder, which has the version in it; and when that name is switched
// off, its person is told where to switch it on.
func TestAnotherProgramIsGivenTheNameThatUpdatesLeave(t *testing.T) {
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	t.Cleanup(account.PretendPackaged(true))

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	alias := filepath.Join(local, "Microsoft", "WindowsApps", filepath.Base(exe))

	if _, err := thisProgram(); err == nil || !strings.Contains(err.Error(), "App execution aliases") {
		t.Errorf("without the name: %v", err)
	}

	if err := os.MkdirAll(filepath.Dir(alias), 0o755); err != nil {
		t.Fatal(err)
	}

	// Windows keeps a link there that is not followed as a file.
	if err := os.Symlink("nowhere", alias); err != nil {
		t.Skip(err)
	}

	if got, err := thisProgram(); err != nil || got != alias {
		t.Errorf("the name is %q (%v), want %q", got, err, alias)
	}
}
