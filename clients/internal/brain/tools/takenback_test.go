package tools

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The approval card's word on taking a call back, per kind of call.
func TestTakenBackSaysOnlyWhatTheProgramKnows(t *testing.T) {
	cases := []struct {
		name string
		tool Tool
		args string
		want string
	}{
		{"a file this program writes", WriteFile{}, `{"path":"/tmp/a.txt","content":"x"}`, Undone},
		{"a file this program edits", EditFile{}, `{"path":"/tmp/a.go"}`, Undone},
		{"a message sent in the owner's name", SendEmail{}, `{"to":"someone@example.invalid","subject":"s","body":"b"}`, NotUndone},
		{"a command that deletes", RunCommand{}, `{"argv":["rm","-rf","/tmp/x"]}`, NotUndone},
		{"a command that only lists", RunCommand{}, `{"argv":["ls","/tmp"]}`, ""},
		{"reading a file", ReadFile{}, `{"path":"/tmp/a.txt"}`, ""},
		// Reading a page reaches another machine and changes nothing: there
		// is nothing to take back, so nothing is said (review, 06.12.2026).
		{"reading a page", FetchURL{}, `{"url":"https://example.invalid/"}`, ""},
		{"no tool at all", nil, `{}`, ""},
	}

	for _, c := range cases {
		if got := TakenBack(c.tool, json.RawMessage(c.args)); got != c.want {
			t.Errorf("%s: TakenBack = %q, want %q", c.name, got, c.want)
		}
	}
}

// A tool is said to be undone only if its own file keeps the previous
// version before writing (undo.Keep): the card must never promise a way
// back that does not exist.
func TestEveryToolSaidToBeUndoneKeepsTheFileFirst(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}

	for name := range keptBeforeWriting {
		decl := regexp.MustCompile(`\) Name\(\) string \{ return "` + regexp.QuoteMeta(name) + `" \}`)
		found := false

		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
				continue
			}

			src, err := os.ReadFile(f.Name())
			if err != nil {
				t.Fatal(err)
			}

			if !decl.Match(src) {
				continue
			}

			found = true

			if !strings.Contains(string(src), "undo.Keep(") {
				t.Errorf("%s (%s) is said to be undone, but its file never calls undo.Keep", name, f.Name())
			}
		}

		if !found {
			t.Errorf("%s is said to be undone, but no tool has that name", name)
		}
	}
}
