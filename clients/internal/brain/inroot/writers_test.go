package inroot_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	_ "pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/inroot"
	"pn-scripts-assistant/internal/brain/mcp"
	"pn-scripts-assistant/internal/brain/org"
	"pn-scripts-assistant/internal/brain/skills"
	"pn-scripts-assistant/internal/brain/team"
)

/*
 * Review 7.1 and the soak of 14.12.2026: a brain moved, or its drive
 * pulled out, while the program ran, and the next thing saved made its
 * folder again at the place it left: an empty ghost of the brain, which
 * the next look around takes for one and a move into that place fails
 * on. Every writer that makes a folder in the brain makes it through
 * inroot.MkdirAll, which makes nothing at a brain's place once the brain
 * is not there.
 *
 * Each writer is run twice: on a brain that is there, where it must write
 * (so a writer that refuses for another reason does not pass), and on the
 * place a brain left, which must still not exist afterwards.
 */
func TestNoWriterMakesAgainThePlaceABrainLeft(t *testing.T) {
	writers := map[string]func(root string) error{
		"a skill": func(root string) error {
			return skills.Save(root, skills.Skill{Name: "travel_planning", When: "my own way of planning trips", How: "mine"})
		},
		"a skill switched off": func(root string) error { return skills.SetEnabled(root, "travel_planning", false) },
		"a specialist": func(root string) error {
			return team.Save(root, team.Agent{Name: "alex", Title: "Alex", For: "backend work", Job: "software.backend_engineer"})
		},
		"a unit": func(root string) error {
			return org.Save(root, org.Unit{Name: "engineering", Title: "Engineering",
				Seats: []org.Position{{Name: "somebody", Title: "Somebody", Job: "software.backend_engineer"}}})
		},
		"an integration": func(root string) error {
			return mcp.Open(root).Put(mcp.Server{ID: "files", Title: "Files", Transport: "stdio", Command: []string{"mcp-files"}})
		},
		"a copy of the settings": func(root string) error {
			if config.KeepACopy(root, "a test") == "" {
				return errors.New("nothing kept")
			}

			return nil
		},
	}

	for what, write := range writers {
		here := t.TempDir()
		os.WriteFile(config.Path(here), []byte("BRAIN_FREEDOM=ask\n"), 0o600)

		if err := write(here); err != nil {
			t.Errorf("%s was not written in a brain that is there: %v", what, err)

			continue
		}

		left := filepath.Join(t.TempDir(), "Brain")

		err := write(left)

		if _, statErr := os.Stat(left); statErr == nil {
			t.Errorf("%s made again the place a brain left (%v)", what, err)
		}

		if err == nil {
			t.Errorf("%s said it was saved where the brain is not", what)
		}
	}
}

// What inroot.MkdirAll itself does: a folder in a brain that is there is
// made, as os.MkdirAll would; at the place a brain left, nothing, and
// the error says why.
func TestAFolderIsMadeOnlyInABrainThatIsThere(t *testing.T) {
	root := t.TempDir()

	if err := inroot.MkdirAll(root, filepath.Join(root, "a", "b"), 0o700); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Stat(filepath.Join(root, "a", "b")); err != nil || !info.IsDir() {
		t.Fatal("the folder was not made in a brain that is there")
	}

	left := filepath.Join(t.TempDir(), "Brain")

	if err := inroot.MkdirAll(left, filepath.Join(left, "skills"), 0o700); !errors.Is(err, inroot.ErrLeft) {
		t.Errorf("at the place a brain left: %v", err)
	}

	if _, err := os.Stat(left); err == nil {
		t.Error("the place a brain left was made again")
	}

	// A file where the brain was is not a brain either.
	file := filepath.Join(t.TempDir(), "Brain")
	os.WriteFile(file, nil, 0o600)

	if err := inroot.MkdirAll(file, filepath.Join(file, "skills"), 0o700); !errors.Is(err, inroot.ErrLeft) {
		t.Errorf("a file where the brain was: %v", err)
	}

	// A folder outside the brain is not one this makes.
	if err := inroot.MkdirAll(root, filepath.Join(t.TempDir(), "x"), 0o700); err == nil {
		t.Error("a folder outside the brain was made through it")
	}
}

/*
 * A writer added tomorrow is held to it too: no file of the program makes
 * a folder from a brain's root with os.MkdirAll. (A root of package os,
 * os.Root, is another thing and is not matched.)
 */
func TestNoFileMakesABrainsFolderWithoutIt(t *testing.T) {
	made := regexp.MustCompile(`\bos\.MkdirAll\(([^)]*\b(root|Root|b\.root)\b|Folder\(|places\.)`)

	var found []string

	for _, top := range []string{"../..", "../../../cmd"} {
		filepath.WalkDir(top, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}

			raw, _ := os.ReadFile(path)

			for n, line := range strings.Split(string(raw), "\n") {
				if made.MatchString(line) {
					found = append(found, path+":"+strconv.Itoa(n+1)+": "+strings.TrimSpace(line))
				}
			}

			return nil
		})
	}

	for _, f := range found {
		t.Errorf("makes a folder in a brain without inroot.MkdirAll: %s", f)
	}
}
