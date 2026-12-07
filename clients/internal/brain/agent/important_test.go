package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/risk"
	"pn-scripts-assistant/internal/brain/tools"
)

// undoable is a tool that changes something, named after the real one whose
// "can it be put back" the program knows.
type undoable struct{ counted }

func (undoable) Risk() tools.Risk { return tools.Mutating }

// reachingOut changes something somewhere else.
type reachingOut struct{ undoable }

func (reachingOut) LeavesTheMachine() bool { return true }

func callOf(name, args string) *scripted {
	return &scripted{replies: []llm.Response{{
		Content:   "Doing it.",
		ToolCalls: []llm.ToolCall{{ID: "c1", Name: name, Arguments: json.RawMessage(args)}},
	}}}
}

// asGranted is the book's answer under "granted" and "important" with
// nothing allowed: a change asks.
func asGranted(_, _ string, changes bool, _ risk.Level) permits.Answer {
	if changes {
		return permits.Ask
	}

	return permits.Allow
}

/*
 * „Само за важното“ (1.6.0, ADR 0009): a file this program writes, whose
 * previous version is kept for undo, is written without asking; what cannot
 * be put back (an online calendar written) and what the program does not
 * know it can put back (any other change) are asked.
 */
func TestOnlyWhatMattersLetsThroughOnlyWhatCanBePutBack(t *testing.T) {
	dir := t.TempDir()
	note := `{"path":"` + filepath.ToSlash(filepath.Join(dir, "notes.md")) + `"}`

	for _, c := range []struct {
		tool      tools.Tool
		args      string
		important bool
		brief     Brief
		runs      bool
	}{
		{undoable{counted{name: "write_file"}}, note, true, Brief{}, true},
		{undoable{counted{name: "write_file"}}, note, false, Brief{}, false},
		{reachingOut{undoable{counted{name: "write_calendar"}}}, `{}`, true, Brief{}, false},
		{undoable{counted{name: "run_command"}}, `{"argv":["make"]}`, true, Brief{}, false},
		// A path that is not plainly a file of its own: asked.
		{undoable{counted{name: "write_file"}}, `{"path":"notes.md"}`, true, Brief{}, false},
		// High and critical work are asked through it, as through a standing yes.
		{undoable{counted{name: "write_file"}}, note, true, Brief{Risk: risk.High}, false},
		{undoable{counted{name: "write_file"}}, note, true, Brief{Risk: risk.Critical}, false},
		// A protected file is asked whatever the setting.
		{undoable{counted{name: "write_file"}}, `{"path":"/home/you/.ssh/id_ed25519"}`, true, Brief{}, false},
		// And what another program asked for is its person's.
		{undoable{counted{name: "write_file"}}, note, true, Brief{AskedBy: "another program"}, false},
	} {
		ran := 0

		var tool tools.Tool

		switch x := c.tool.(type) {
		case undoable:
			x.ran = &ran
			tool = x
		case reachingOut:
			x.ran = &ran
			tool = x
		}

		loop, db := newLoop(t, tool)
		loop.MayI = asGranted

		important := c.important
		loop.PutBackUnasked = func(tool tools.Tool, args json.RawMessage) bool {
			return important && tools.PutBackFreely(tool, args, "")
		}

		conv, _ := db.NewConversation("t")

		brief := c.brief
		brief.WithTools = true

		res, err := loop.RunBrief(context.Background(), conv, callOf(tool.Name(), c.args), nil, brief)
		if err != nil {
			t.Fatal(err)
		}

		if got := ran == 1; got != c.runs {
			t.Errorf("%s %s (important %v, brief %+v): ran %v, want %v; waiting %d",
				tool.Name(), c.args, c.important, c.brief, got, c.runs, len(res.Pending))
		}

		if !c.runs && len(res.Pending) != 1 {
			t.Errorf("%s %s: not run, and not put to its person either: %+v", tool.Name(), c.args, res.Pending)
		}
	}
}

// A refusal is a refusal under it too.
func TestOnlyWhatMattersDoesNotOverruleARefusal(t *testing.T) {
	ran := 0

	loop, db := newLoop(t, undoable{counted{name: "write_file", ran: &ran}})
	loop.MayI = func(string, string, bool, risk.Level) permits.Answer { return permits.Refuse }
	loop.PutBackUnasked = func(tools.Tool, json.RawMessage) bool { return true }

	conv, _ := db.NewConversation("t")

	res, err := loop.RunBrief(context.Background(), conv, callOf("write_file", `{"path":"/tmp/notes.md"}`), nil,
		Brief{WithTools: true})
	if err != nil {
		t.Fatal(err)
	}

	if ran != 0 || len(res.Pending) != 0 {
		t.Errorf("a refused write ran (%d) or was asked (%d)", ran, len(res.Pending))
	}
}
