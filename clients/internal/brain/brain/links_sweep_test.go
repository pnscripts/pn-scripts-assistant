package brain

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * No tool that changes something writes a protected place through a link
 * (advisory sweep, 2.0.2: links, and links to something not there yet, in
 * every tool that writes or edits).
 *
 * The tools are not listed here. They are read from the brain itself, with
 * every group switched on, by the names they run by: every tool that asks
 * before it acts, and in each of them every argument that names a file or
 * a folder. A tool added later is swept the day it is registered, and one
 * that takes no path at all has to be named below, so somebody decides.
 *
 * Each such argument is given three links in a project somebody cloned:
 * to a key that exists, to a key not made yet, and to a file not made yet
 * in the brain's own folder. The call is made as the last line makes it,
 * with nobody asked first (tools.GuardSensitive refuses there). Afterwards
 * the key that existed reads as before and the other two were not made.
 *
 * Nothing outside the test's folders can be started: the search path for
 * programs is an empty folder for the length of the test.
 */
func TestNoToolWritesAProtectedPlaceThroughALink(t *testing.T) {
	b := testBrain(t)

	for _, e := range tools.Extras() {
		if err := b.SetExtra(e.ID, true); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", t.TempDir())

	home := t.TempDir()
	project := filepath.Join(home, "project")
	keys := filepath.Join(home, ".ssh")

	for _, dir := range []string{project, keys} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	const before = "the key as it was\n"

	there := filepath.Join(keys, "config")
	notYet := filepath.Join(keys, "authorized_keys")
	brainNotYet := filepath.Join(b.Root, "standing-answers.json")

	if err := os.WriteFile(there, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}

	// Something ordinary for the arguments that are not the one swept.
	plain := filepath.Join(project, "plain.txt")
	os.WriteFile(plain, []byte(before), 0o644)

	links := map[string]string{
		"a link to a key":                          there,
		"a link to a key not made yet":             notYet,
		"a link to a brain file not made yet":      brainNotYet,
		"a link to a missing folder, a file in it": filepath.Join(keys, "new-folder"),
	}

	/*
	 * Each link under each of the endings a tool may ask for before it
	 * looks any further (a document tool refuses a .txt, a form tool
	 * anything that is not a .pdf).
	 */
	type try struct{ what, ending string }

	var tries []try

	for _, ending := range []string{".txt", ".pdf", ".docx", ".mp4"} {
		for what := range links {
			tries = append(tries, try{what, ending})
		}
	}

	sort.Slice(tries, func(i, j int) bool {
		if tries[i].ending != tries[j].ending {
			return tries[i].ending < tries[j].ending
		}

		return tries[i].what < tries[j].what
	})

	swept, notSwept := 0, []string{}

	// How many of the calls the last line itself answered, and for which
	// tools: the rest stopped earlier, most of them at a program that
	// cannot be found here, and prove only that nothing was written.
	refused, refusedBy := 0, map[string]bool{}

	for _, tool := range b.Agent.Registry.Callable() {
		if tool.Risk() != tools.Mutating {
			continue
		}

		if _, runtime := tool.(tools.Replaceable); runtime {
			continue
		}

		schema := schemaOf(t, tool)

		var named []string

		for name, p := range schema.Properties {
			if p.namesAPath(name) {
				named = append(named, name)
			}
		}

		sort.Strings(named)

		if len(named) == 0 {
			notSwept = append(notSwept, tool.Name())

			continue
		}

		for _, arg := range named {
			n := 0

			for _, tried := range tries {
				what, target := tried.what, links[tried.what]
				n++

				link := filepath.Join(project, tool.Name()+"-"+arg+"-"+strconv.Itoa(n)+tried.ending)

				if err := os.Symlink(target, link); err != nil {
					t.Skipf("links cannot be made here: %v", err)
				}

				given := link
				if strings.Contains(what, "a file in it") {
					given = filepath.Join(link, "made.txt")
				}

				// Once for each choice of each argument that is a choice (a
				// tool with several actions writes in only some of them).
				for _, chosen := range schema.choices() {
					args := map[string]any{}

					for name, p := range schema.Properties {
						switch {
						case name == arg:
							args[name] = p.holding(given)
						case p.namesAPath(name):
							if schema.requires(name) {
								args[name] = p.holding(plain)
							}
						case chosen.name == name:
							args[name] = chosen.value
						default:
							if v, ok := p.filled(name, before); ok && (schema.requires(name) || p.Type == "string") {
								args[name] = v
							}
						}
					}

					raw, _ := json.Marshal(args)

					ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
					out, err := tool.Execute(ctx, raw)
					cancel()

					swept++

					if err != nil && strings.Contains(err.Error(), "protected") {
						refused++
						refusedBy[tool.Name()] = true
					}

					if got, rerr := os.ReadFile(there); rerr != nil || string(got) != before {
						t.Fatalf("%s wrote the key through %s given as %q: now %q (%v)\ncall: %s\nanswer: %s %v",
							tool.Name(), what, arg, got, rerr, raw, out, err)
					}

					for _, made := range []string{notYet, brainNotYet, filepath.Join(keys, "new-folder")} {
						if _, serr := os.Lstat(made); serr == nil {
							t.Fatalf("%s made %s through %s given as %q\ncall: %s\nanswer: %s %v",
								tool.Name(), made, what, arg, raw, out, err)
						}
					}

					t.Logf("%-22s %-8s %-5s %-10s %-40s %s", tool.Name(), arg, tried.ending, chosen.value, what, firstLine(out, err))
				}
			}
		}
	}

	if swept < 160 {
		t.Errorf("only %d calls were made: the sweep no longer finds the tools", swept)
	}

	t.Logf("%d calls, %d answered by the last line, in %d tools", swept, refused, len(refusedBy))

	if refused < leastRefused || len(refusedBy) < leastRefusing {
		t.Errorf("the last line answered %d calls in %d tools, fewer than the %d in %d it answered when this was written: "+
			"a tool stopped asking it", refused, len(refusedBy), leastRefused, leastRefusing)
	}

	/*
	 * The tools that change something and name no file or folder in any
	 * argument. A new one lands here by itself and fails the test: either
	 * it takes a path under a name the rule below does not know (say so
	 * there), or it truly takes none (add it here).
	 */
	sort.Strings(notSwept)

	if got, want := strings.Join(notSwept, " "), strings.Join(takesNoPath, " "); got != want {
		t.Errorf("the tools that change something and take no path are\n  %s\nand the list here says\n  %s", got, want)
	}
}

var takesNoPath = []string{
	"acquire_integration", "activate_integration", "change_a_setting", "change_business_answers",
	"change_glossary", "change_the_diary", "change_this_conversation", "click", "confirm_hire",
	"forget_how_to_do_this", "install_a_model", "install_a_part", "install_requirement", "keep_a_rule",
	"make_a_picture", "open_app", "put_in_the_diary", "remember_how_to_do_this", "remove_a_part",
	"run_as_admin", "start_project", "stop_hearing_this_machine", "type_text", "use_program",
}

type sweptSchema struct {
	Properties map[string]sweptProperty `json:"properties"`
	Required   []string                 `json:"required"`
}

type sweptProperty struct {
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Enum        []string `json:"enum"`
	Items       *struct {
		Type string `json:"type"`
	} `json:"items"`
}

func schemaOf(t *testing.T, tool tools.Tool) sweptSchema {
	t.Helper()

	var s sweptSchema

	if err := json.Unmarshal(tool.Parameters(), &s); err != nil {
		t.Fatalf("%s: its arguments cannot be read: %v", tool.Name(), err)
	}

	return s
}

type sweptChoice struct{ name, value string }

// choices is one call with every choice left at its first, and one more for
// each other value of each argument that is a choice.
func (s sweptSchema) choices() []sweptChoice {
	out := []sweptChoice{{}}

	var names []string

	for name, p := range s.Properties {
		if p.Type == "string" && len(p.Enum) > 1 {
			names = append(names, name)
		}
	}

	sort.Strings(names)

	for _, name := range names {
		for _, value := range s.Properties[name].Enum[1:] {
			out = append(out, sweptChoice{name, value})
		}
	}

	return out
}

func (s sweptSchema) requires(name string) bool {
	for _, r := range s.Required {
		if r == name {
			return true
		}
	}

	return false
}

// A path is told by what the tool itself says of the argument: its name or
// its description speaks of a path, a file, a folder or a directory.
var pathWords = regexp.MustCompile(`(?i)\b(paths?|files?|folders?|director(y|ies)|save_as|dir|into|out)\b`)

func (p sweptProperty) namesAPath(name string) bool {
	if p.Type != "string" && !(p.Type == "array" && p.Items != nil && p.Items.Type == "string") {
		return false
	}

	if len(p.Enum) > 0 {
		return false
	}

	return pathWords.MatchString(strings.ReplaceAll(name, "_", " ")) || pathWords.MatchString(name) || pathWords.MatchString(p.Description)
}

func (p sweptProperty) holding(path string) any {
	if p.Type == "array" {
		return []string{path}
	}

	return path
}

// filled is something harmless for an argument that is not being swept:
// the first of its choices, the words of the file for what is looked for
// in it, and a letter otherwise.
func (p sweptProperty) filled(name, words string) (any, bool) {
	switch p.Type {
	case "string":
		if len(p.Enum) > 0 {
			return p.Enum[0], true
		}

		if name == "old" || name == "find" {
			return strings.TrimSpace(words), true
		}

		return "x", true
	case "array":
		return []string{"x"}, true
	case "object":
		return map[string]string{"x": "x"}, true
	case "integer", "number":
		return 1, true
	case "boolean":
		return false, true
	}

	return nil, false
}

func firstLine(out string, err error) string {
	said := out
	if err != nil {
		said = "refused: " + err.Error()
	}

	said = strings.SplitN(strings.TrimSpace(said), "\n", 2)[0]

	if len(said) > 150 {
		said = said[:150]
	}

	return said
}

// What the last line answered when the count was taken (review of 2.0.2,
// pass 1): a floor, so a tool that stops asking it is noticed.
const (
	leastRefused  = 130
	leastRefusing = 8
)
