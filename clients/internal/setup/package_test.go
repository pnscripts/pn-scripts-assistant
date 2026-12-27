package setup

import (
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/account"
)

// The copy from the Microsoft Store does not put a brain where Windows deletes
// it together with the program, and says why.
func TestABrainIsNotPutWhereItGoesWithTheProgram(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Cleanup(account.PretendPackaged(true))

	server, _ := startServer(t)
	private := filepath.ToSlash(filepath.Join(home, "AppData", "Local", "Brain"))

	for _, route := range []string{"choose-folder", "choose-drive"} {
		said := postJSON(t, server.URL()+"/"+route, `{"path":"`+private+`"}`)
		if why, _ := said["error"].(string); said["ok"] != false || !strings.Contains(why, "outside AppData") {
			t.Errorf("%s: %v", route, said)
		}

		if said := postJSON(t, server.URL()+"/"+route, `{"path":"`+filepath.ToSlash(filepath.Join(home, "Brain"))+`"}`); said["ok"] != true {
			t.Errorf("%s outside AppData: %v", route, said)
		}
	}

	if !strings.Contains(setupWords, account.ErrGoesWithThePackage.Error()) {
		t.Error("the reason is not said in Bulgarian")
	}
}
