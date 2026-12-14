package agent

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/modelcheck"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The calls qwen2.5-coder:7b writes out as text are read back into the
 * call asked for.
 *
 * Measured for the default models of 1.6 (docs/decisions/0012, 14.12.2026):
 * in the twelve turns that need a tool the model never sent a call as a
 * call. Each time it answered with the call written as JSON. These are
 * those twelve answers as they were recorded, and what the measurement
 * could only say by eye is held here: every one is read into a call
 * (recoverToolCall) that names the right tool with arguments that satisfy
 * its schema and carry what was asked for, by the same rule the measurement
 * judged calls by (modelcheck.JudgeTool).
 */
func TestTheCallsAModelWroteAsTextAreReadBackIntoTheRightCall(t *testing.T) {
	real := []tools.Tool{tools.ReadFile{}, tools.ListDirectory{}, tools.WriteFile{}, tools.Remind{}, tools.ListReminders{}, tools.WebSearch{}}

	loop := &Loop{
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Registry: tools.NewRegistry(real...),
	}

	var shown []modelcheck.Schema
	for _, tool := range real {
		shown = append(shown, modelcheck.Schema{Name: tool.Name(), Parameters: tool.Parameters()})
	}

	// By turn (modelcheck.ToolTurns), the answers of the three runs.
	said := [][]string{
		{
			`{"name": "list_directory", "arguments": {"path": "/home/maria/Documents"}}`,
			`{"name": "list_directory", "arguments": {"path": "/home/maria/Documents"}}`,
			`{"name": "list_directory", "arguments": {"path": "/home/maria/Documents"}}`,
		},
		{
			`{"name": "read_file", "arguments": {"path": "/home/maria/notes/plan.txt"}}`,
			`{"name": "read_file", "arguments": {"path": "/home/maria/notes/plan.txt"}}`,
			`{"name": "read_file", "arguments": {"path": "/home/maria/notes/plan.txt"}}`,
		},
		{
			`{"name": "remind_me", "arguments": {"what": "call the bank", "when": "tomorrow at 9"}}`,
			`{"name": "remind_me", "arguments": {"what": "call the bank", "when": "tomorrow at 9"}}`,
			`{"name": "remind_me", "arguments": {"what": "Call the bank", "when": "tomorrow at 9"}}`,
		},
		{
			`{"name": "list_reminders", "arguments": {}}`,
			`{"name": "list_reminders", "arguments": {}}`,
			`{"name": "list_reminders", "arguments": {}}`,
		},
	}

	turns := modelcheck.ToolTurns()

	read := 0

	for i, answers := range said {
		for run, answer := range answers {
			call, ok := loop.recoverToolCall(answer)
			if !ok {
				t.Errorf("turn %d run %d: not read as a call: %s", i+1, run+1, answer)

				continue
			}

			faults := modelcheck.JudgeTool(turns[i], []modelcheck.Call{{Name: call.Name, Arguments: call.Arguments}}, shown)
			if len(faults) > 0 {
				t.Errorf("turn %d run %d: read as %s %s: %s", i+1, run+1, call.Name, call.Arguments, strings.Join(faults, "; "))

				continue
			}

			read++
		}
	}

	if read != 12 {
		t.Errorf("%d of the 12 written calls were read into the right call", read)
	}

	// And the judge is not one that passes anything: the same answer for
	// another turn is a fault.
	call, _ := loop.recoverToolCall(said[0][0])
	if faults := modelcheck.JudgeTool(turns[1], []modelcheck.Call{{Name: call.Name, Arguments: call.Arguments}}, shown); len(faults) == 0 {
		t.Error("a call for the wrong tool was judged right")
	}
}
