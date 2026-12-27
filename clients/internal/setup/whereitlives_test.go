package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/storage"
)

// A folder that would not be used is refused as it is chosen, with the way
// that works, and not accepted and forgotten.
func TestAFolderThatWouldNotBeUsedIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		say func(*Server)
		in  string
		why error
	}{
		"beside a running assistant": {(*Server).Beside, t.TempDir(), ErrOpenNow},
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
	why := map[error]error{
		paths.ErrNotKept: errTemporary, storage.ErrIntoItself: errInside, storage.ErrInTheWay: errInTheWay,
		storage.ErrNoRoom: errNoRoom, storage.ErrLeadsOut: errLeadsOut,
		ErrRunsThere: ErrRunsThere, ErrOpenNow: ErrOpenNow,
	}

	for _, lang := range []string{"bg_BG.UTF-8", "en_GB.UTF-8"} {
		t.Setenv("LC_ALL", lang)

		if systemLanguage() != lang[:2] {
			t.Skip("this system says its language another way")
		}

		for one, english := range why {
			_, text := NotKept("/a/new", "/a/old", fmt.Errorf("/a/new: %w", one))

			for _, want := range []string{"/a/new", "/a/old"} {
				if !strings.Contains(text, want) {
					t.Errorf("%s: %q is not in\n%s", lang, want, text)
				}
			}

			if said := strings.Contains(text, english.Error()); said != (lang[:2] == "en") {
				t.Errorf("%s: the reason %q in\n%s", lang, english, text)
			}
		}
	}
}

// What only the one who moves the brain knows is said as the folder is
// chosen, not when setup is over (second review of 2.0.8).
func TestAFolderTheMoveWouldRefuseIsRefusedAsItIsChosen(t *testing.T) {
	server, _ := startServer(t)
	chosen := filepath.Join(t.TempDir(), "Brain")

	server.AskOf(func(folder string) error {
		if folder != chosen {
			t.Errorf("asked of %s", folder)
		}

		return fmt.Errorf("%s: %w", folder, storage.ErrNoRoom)
	})

	for _, route := range []string{"choose-folder", "choose-drive"} {
		said := postJSON(t, server.URL()+"/"+route, `{"path":"`+filepath.ToSlash(chosen)+`"}`)
		if said["ok"] != false || said["error"] != errNoRoom.Error() {
			t.Errorf("%s: %v", route, said)
		}
	}
}
