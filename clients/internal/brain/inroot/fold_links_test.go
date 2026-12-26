package inroot_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"pn-scripts-assistant/internal/brain/inroot"
)

// leads makes a folder's link: a junction on Windows, which anybody may make
// and Go does not call a link.
func leads(t *testing.T, at, to string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(at), 0o700)

	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, to).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}

		return
	}

	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

/*
 * Review 3 of 2.0.5: a brain that has a link to its own folder at the old place
 * holds the only copy of what is there, by two names. The two were found alike
 * and one was removed, and with it the file.
 */
func TestWhatALinkInTheBrainLeadsToIsNotLetGo(t *testing.T) {
	for name, make := range map[string]func(t *testing.T, ghost, into string){
		"the folder itself": func(t *testing.T, ghost, into string) {
			leads(t, filepath.Join(into, "skills"), filepath.Join(ghost, "skills"))
		},
		"a folder deeper in it": func(t *testing.T, ghost, into string) {
			leads(t, filepath.Join(into, "skills", "deep", "er"), filepath.Join(ghost, "skills", "deep", "er"))
		},
		"the whole old place": func(t *testing.T, ghost, into string) {
			leads(t, filepath.Join(into, "voice", "old"), ghost)
		},
		"another folder of it": func(t *testing.T, ghost, into string) {
			leads(t, filepath.Join(into, "agents"), filepath.Join(ghost, "skills", "deep"))
		},
		"a link to a link": func(t *testing.T, ghost, into string) {
			between := filepath.Join(t.TempDir(), "between")
			leads(t, between, filepath.Join(ghost, "skills"))
			leads(t, filepath.Join(into, "skills"), between)
		},
		"one file by a second name": func(t *testing.T, ghost, into string) {
			os.MkdirAll(filepath.Join(into, "skills", "deep", "er"), 0o700)

			if err := os.Link(filepath.Join(ghost, "skills", "deep", "er", "x.md"), filepath.Join(into, "skills", "deep", "er", "x.md")); err != nil {
				t.Skip(err)
			}
		},
		"a link to one file": func(t *testing.T, ghost, into string) {
			os.MkdirAll(filepath.Join(into, "skills"), 0o700)

			if err := os.Symlink(filepath.Join(ghost, "skills", "top.md"), filepath.Join(into, "skills", "top.md")); err != nil {
				t.Skip(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			ghost, into := filepath.Join(t.TempDir(), "Brain"), t.TempDir()

			put(t, filepath.Join(into, ".brain-root.json"), `{"id":"1"}`)
			put(t, filepath.Join(ghost, "skills", "top.md"), "the only copy")
			put(t, filepath.Join(ghost, "skills", "deep", "er", "x.md"), "the only copy below")
			make(t, ghost, into)

			// What the brain shows, by every name it has.
			before := map[string]string{}

			for _, rel := range []string{"skills/top.md", "skills/deep/er/x.md", "agents/er/x.md", "voice/old/skills/top.md", "voice/old/skills/deep/er/x.md"} {
				if raw, err := os.ReadFile(filepath.Join(into, filepath.FromSlash(rel))); err == nil {
					before[rel] = string(raw)
				}
			}

			if len(before) == 0 {
				t.Fatal("the link leads nowhere: the test shows nothing")
			}

			if _, err := inroot.FoldIn(ghost, into, made, moved); err != nil {
				t.Fatal(err)
			}

			for rel, text := range before {
				if got := read(filepath.Join(into, filepath.FromSlash(rel))); got != text {
					t.Errorf("%s in the brain holds %q, was %q", rel, got, text)
				}
			}
		})
	}
}

// A link in the brain that leads anywhere else changes nothing.
func TestAGhostIsFoldedInBesideALinkToAnotherFolder(t *testing.T) {
	ghost, into := filepath.Join(t.TempDir(), "Brain"), t.TempDir()

	put(t, filepath.Join(into, ".brain-root.json"), `{"id":"1"}`)
	put(t, filepath.Join(ghost, "skills", "top.md"), "saved while away")
	leads(t, filepath.Join(into, "voice", "mine"), t.TempDir())

	folded, err := inroot.FoldIn(ghost, into, made, moved)
	if err != nil || !folded.Removed {
		t.Errorf("not folded in: %+v %v", folded, err)
	}

	if got := read(filepath.Join(into, "skills", "top.md")); got != "saved while away" {
		t.Errorf("the brain holds %q", got)
	}
}
