package brain

import (
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/connect"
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

	plans, err := (&Brain{}).ConnectPlans()
	if err != nil || len(plans) != len(connect.Clients) {
		t.Fatalf("without the name: %v %v", plans, err)
	}

	for _, plan := range plans {
		if plan.State != connect.StateNoName || plan.Entry != "" {
			t.Errorf("without the name: %+v", plan)
		}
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
