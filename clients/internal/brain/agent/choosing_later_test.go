package agent

import (
	"fmt"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
)

/*
 * What a message asks for is offered, also late in a conversation.
 *
 * The tools a conversation was already shown are kept, so that the model
 * need not read its list anew. On the first turn of small talk they fill
 * the whole budget, and from then on a tool the person asked for by its
 * plain cue ("save that in a file", "resize this picture") found no room:
 * the kept ones were counted before it, in the order of the alphabet. Seen
 * in the window: "Good evening", then "Resize holiday.png to 200 pixels
 * wide", and the answer was that there is no tool for that.
 */
func TestWhatIsAskedForNowComesBeforeWhatWasOnlyKept(t *testing.T) {
	var all []llm.ToolSpec

	// Thirty tools nobody asks for by a cue, each a twentieth of the budget.
	for i := 0; i < 30; i++ {
		all = append(all, llm.ToolSpec{Name: fmt.Sprintf("about_%02d", i), Description: strings.Repeat("x", HowMuchSchema/20)})
	}

	all = append(all,
		llm.ToolSpec{Name: "write_file", Description: strings.Repeat("x", HowMuchSchema/20)},
		llm.ToolSpec{Name: "edit_file", Description: strings.Repeat("x", HowMuchSchema/20)},
		llm.ToolSpec{Name: "use_program", Description: strings.Repeat("x", HowMuchSchema/20)},
		llm.ToolSpec{Name: "read_file", Description: "always there"})

	first := Choosing{}.choose(all, "good evening", nil)
	if got := offered(first); got["write_file"] || got["edit_file"] || got["use_program"] || !got["read_file"] {
		t.Fatalf("small talk was offered %v", got)
	}

	already := map[string]bool{}
	for _, s := range first {
		already[s.Name] = true
	}

	if len(already) < 15 {
		t.Fatalf("the first turn did not fill the budget: %d tools", len(already))
	}

	for asked, want := range map[string]string{
		"write that down in a file":                 "write_file",
		"Запиши това във файл notes.txt":            "write_file",
		"Please fix the typo in notes.txt":          "edit_file",
		"Моля, поправи грешката в notes.txt":        "edit_file",
		"Resize /home/you/a.png to 200 pixels wide": "use_program",
		"Преоразмери снимката a.png до 200 пиксела": "use_program",
		"please use about_29 for this":              "about_29",
	} {
		second := offered(Choosing{}.choose(all, asked, already))
		if !second[want] {
			t.Errorf("%s was withheld from %q in a conversation that began with small talk", want, asked)
		}

		if !second["read_file"] {
			t.Errorf("read_file was dropped for %q", asked)
		}

		// What was kept stays as far as there is room: most of it.
		kept := 0
		for name := range already {
			if second[name] {
				kept++
			}
		}

		if kept < len(already)-2 {
			t.Errorf("%q: only %d of %d tools already shown were kept", asked, kept, len(already))
		}
	}
}
