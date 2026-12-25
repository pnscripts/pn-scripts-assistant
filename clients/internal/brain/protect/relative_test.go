package protect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

/*
 * F3 of the review of 2.0.2: a tool that is given a folder counts a relative
 * path from that folder, and the question was asked of the same words counted
 * from the folder this program runs in. A build "into" a link of the project
 * was refused at the end instead of asked about, and "../brain/x" reached the
 * brain's own folder with no question before the tool's last check.
 */
func TestARelativePathIsAlsoCountedFromTheFolderOfTheCall(t *testing.T) {
	root := fresh(t)
	base := t.TempDir()
	project := filepath.Join(base, "project")

	for _, dir := range []string{project, filepath.Join(base, ".ssh"), filepath.Join(root, "under")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	toBrain, err := filepath.Rel(project, root)
	if err != nil {
		t.Skip("the brain's folder is on another drive")
	}

	sep := string(filepath.Separator)
	call := func(args map[string]any) (string, Rule, bool) {
		raw, _ := json.Marshal(args)

		return InArguments(raw)
	}

	asked := func(what, want string, args map[string]any) {
		t.Helper()

		if held, _, ask := call(args); !ask || held != want {
			t.Errorf("%s: asked %v about %q, want %q", what, ask, held, want)
		}
	}

	brainFile := filepath.Join(toBrain, "permissions.json")
	asked("the brain's folder from the project", filepath.Join(root, "permissions.json"), map[string]any{"dir": project, "path": brainFile})
	asked("the same as one word of a command", filepath.Join(root, "permissions.json"), map[string]any{"folder": project, "args": []string{"-l", brainFile}})

	if err := os.Symlink(filepath.Join(base, ".ssh"), filepath.Join(project, "out")); err != nil {
		t.Logf("links cannot be made here: %v", err)
	} else {
		asked("a build through a link", project+sep+"out", map[string]any{"project": project, "into": "out"})

		// The yes to that question is kept for that place, and only it.
		Learn(root, project+sep+"out")

		if held, _, ask := call(map[string]any{"project": project, "into": "out"}); ask {
			t.Errorf("asked again about %q", held)
		}

		inIt := filepath.Join("out", "config")
		asked("another file through the link", project+sep+inIt, map[string]any{"project": project, "into": inIt})
	}

	// Ordinary words beside a folder are no question.
	for _, args := range []map[string]any{
		{"project": project, "into": "build", "what": "build"},
		{"dir": project, "command": "go test ./... && ls -la"},
		{"dir": project, "content": strings.Repeat("one line\n", 100), "name": "notes"},
		{"dir": filepath.Join(base, "not-there"), "path": "x"},
	} {
		if held, rule, ask := call(args); ask {
			t.Errorf("%v was asked about: %q (%s)", args, held, rule.ID)
		}
	}
}

// A rule of its owner's that names a folder and a file in it holds the file
// when a call gives the two apart.
func TestARuleAcrossTheFolderAndTheFileHolds(t *testing.T) {
	root := fresh(t)
	project := filepath.Join(t.TempDir(), "acme")

	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Save(root, Choices{Extra: []string{"acme/offers"}}); err != nil {
		t.Fatal(err)
	}

	Use(Load(root))

	raw, _ := json.Marshal(map[string]any{"dir": project, "path": "offers/may.txt"})
	if _, rule, ask := InArguments(raw); !ask || rule.ID != "yours" {
		t.Errorf("not asked about (%v, %q)", ask, rule.ID)
	}
}

// A folder that was asked about and allowed answers for what is in it by the
// same rule: a yes to working in a folder is not followed by a question for
// every word of the call.
func TestAnAllowedFolderAnswersForTheWordsBesideIt(t *testing.T) {
	root := fresh(t)
	within := filepath.Join(root, "under")

	if err := os.MkdirAll(within, 0o755); err != nil {
		t.Fatal(err)
	}

	raw, _ := json.Marshal(map[string]any{"dir": within, "command": "ls"})
	if held, _, ask := InArguments(raw); !ask || held != within {
		t.Fatalf("the folder itself was not asked about (%q)", held)
	}

	Learn(root, within)

	if held, _, ask := InArguments(raw); ask {
		t.Errorf("asked again, about %q", held)
	}
}

// A long text beside a folder is not walked name by name.
func TestATextBesideAFolderIsNotTakenForAPath(t *testing.T) {
	fresh(t)

	raw, _ := json.Marshal(map[string]any{"dir": t.TempDir(), "content": strings.Repeat("a/b/../", 200_000)})
	began := time.Now()

	InArguments(raw)

	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("reading the call took %v", took)
	}
}
