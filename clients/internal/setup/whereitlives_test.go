package setup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/protect"
)

// A folder that would not be used is refused as it is chosen, with the way
// that works, and not accepted and forgotten.
func TestAFolderThatWouldNotBeUsedIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		say func(*Server)
		in  string
		why error
	}{
		"beside a running assistant": {(*Server).Beside, t.TempDir(), errOpenNow},
		"a copy with its own folder": {(*Server).StaysHere, t.TempDir(), errStaysHere},
		"a temporary folder":         {func(*Server) {}, temporary, errTemporary},
	} {
		t.Run(name, func(t *testing.T) {
			server, _ := startServer(t)
			c.say(server)

			elsewhere := filepath.ToSlash(filepath.Join(c.in, "Brain"))

			for _, route := range []string{"choose-folder", "choose-drive"} {
				said := postJSON(t, server.URL()+"/"+route, `{"path":"`+elsewhere+`"}`)
				if said["ok"] != false || said["error"] != c.why.Error() {
					t.Errorf("%s: %v", route, said)
				}

				// Where it is already is no change.
				said = postJSON(t, server.URL()+"/"+route, `{"path":"`+filepath.ToSlash(server.brainFolder())+`"}`)
				if said["ok"] != true {
					t.Errorf("%s of the folder it is in: %v", route, said)
				}
			}

			if _, err := os.Stat(elsewhere); err == nil {
				t.Error("the refused folder was made")
			}
		})

		if !strings.Contains(setupWords, c.why.Error()) {
			t.Errorf("%s: the reason is not said in Bulgarian", name)
		}
	}
}

// What it asks about is an answer like the others: kept with them until the
// end, and not alone in the chosen folder.
func TestWhatItAsksAboutIsKeptWithTheOtherAnswers(t *testing.T) {
	server, _ := startServer(t)
	chosen := filepath.Join(t.TempDir(), "Brain")

	if said := postJSON(t, server.URL()+"/choose-folder", `{"path":"`+filepath.ToSlash(chosen)+`"}`); said["ok"] != true {
		t.Fatal(said)
	}

	if said := postJSON(t, server.URL()+"/protection", `{"yours":["/home/you/keys.txt"]}`); said["ok"] != true {
		t.Fatal(said)
	}

	if _, err := os.Stat(chosen); err == nil {
		t.Error("something was written in the chosen folder before setup ended")
	}

	if kept := protect.Load(server.brainFolder()).Extra; len(kept) != 1 {
		t.Errorf("kept with the other answers: %v", kept)
	}
}

func TestWhyTheFolderWasNotChangedIsSaidInTheSystemsLanguage(t *testing.T) {
	for lang, words := range map[string]string{"bg_BG.UTF-8": "вече има файл brain.conf", "en_GB.UTF-8": "already has a file called brain.conf"} {
		t.Setenv("LC_ALL", lang)

		if systemLanguage() != lang[:2] {
			t.Skip("this system says its language another way")
		}

		_, text := NotKept("/a/new", "/a/old", errors.Join(InTheWay{"brain.conf"}))

		for _, want := range []string{words, "/a/new", "/a/old"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q is not in\n%s", lang, want, text)
			}
		}
	}
}
