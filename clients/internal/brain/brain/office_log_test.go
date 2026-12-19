package brain

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/otherprograms"
	"pn-scripts-assistant/internal/brain/rules"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/office"
	"pn-scripts-assistant/internal/business/seat"
)

/*
 * What the joining notice promises of the office's log: which tool, when,
 * how it ended and one short line; never what was said, and never an
 * answer. So nothing a call carried may be in it: no argument, no path,
 * no recipient, no text, and no name somebody else chose for a tool.
 *
 * hostileWords looks like something to keep, and is nothing the redaction
 * knows, so only the log's own rule keeps it out.
 */
const hostileWords = "hunter2-vault-door-code-4417"

// hostileTool is a tool that is not built in: its name, its card and its
// answer are all somebody else's words.
type hostileTool struct {
	name  string
	skill bool
}

func (h hostileTool) Name() string      { return h.name }
func (hostileTool) Description() string { return "Does something for " + hostileWords + "." }
func (hostileTool) Risk() tools.Risk    { return tools.Safe }
func (hostileTool) AddedAtRunTime()     {}
func (h hostileTool) ASkill() bool      { return h.skill }
func (hostileTool) Plain(string) string { return "Its own words: " + hostileWords }
func (hostileTool) Cues() []string      { return nil }
func (hostileTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`)
}

func (hostileTool) Summarize(args json.RawMessage) string {
	return "Look up " + hostileWords + " with " + string(args)
}

func (hostileTool) Execute(context.Context, json.RawMessage) (string, error) {
	return "found " + hostileWords, nil
}

// asks is one turn in which the model asks for one tool once.
func asks(t *testing.T, b *Brain, name string, args map[string]any) agent.Result {
	t.Helper()

	conv, err := b.DB.NewConversation("a call of " + name)
	if err != nil {
		t.Fatal(err)
	}

	raw, _ := json.Marshal(args)
	model := &askingOnce{call: llm.ToolCall{ID: "c1", Name: name, Arguments: raw}}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	res, err := b.Agent.Run(ctx, conv, model, []llm.Message{{Role: llm.RoleUser, Content: "Please do it."}})
	if err != nil {
		t.Fatalf("the turn with %s failed: %v", name, err)
	}

	return res
}

func TestNothingOfACallReachesTheOfficesLog(t *testing.T) {
	w := newOfficeWorld(t)
	ctx := context.Background()

	admin := w.start(5)
	pat := w.brain()

	w.join(admin, pat, "Pat", office.Member, false)

	if _, err := admin.SetOfficeApprovals([]office.Approval{
		{ID: "a1", Action: rules.Send, Who: office.Who{Role: office.WhoAdmin}, Note: "Anything sent"},
	}); err != nil {
		t.Fatal(err)
	}

	round(pat)

	integration := "mcp__" + hostileWords + "__lookup"
	skill := "how_to_" + hostileWords

	for _, added := range []hostileTool{{name: integration}, {name: skill, skill: true}} {
		if err := pat.Agent.Registry.Register(added); err != nil {
			t.Fatal(err)
		}
	}

	ran := sends(t, pat)

	// A built in tool that asks first: the card names the path and the text.
	path := filepath.Join(t.TempDir(), hostileWords+".txt")

	res := asks(t, pat, "write_file", map[string]any{"path": path, "content": "The code is " + hostileWords})
	if len(res.Pending) != 1 || !strings.Contains(res.Pending[0].Summary, hostileWords) {
		t.Fatalf("the card of write_file: %+v", res.Pending)
	}

	if _, err := pat.Decide(ctx, res.Pending[0].ID, false); err != nil {
		t.Fatal(err)
	}

	// A part of a merged tool, called by the merged name.
	asks(t, pat, "todo", map[string]any{"action": "add", "text": "Call " + hostileWords, "list": hostileWords})

	// A tool of an integration and a skill: named by somebody else.
	asks(t, pat, integration, map[string]any{"q": hostileWords})
	asks(t, pat, skill, map[string]any{"q": hostileWords})

	// A name the model made up (it leaves no line on the record).
	asks(t, pat, "no_such_"+hostileWords, map[string]any{"q": hostileWords})

	// What the program writes on the record itself, with a person's words.
	for _, own := range []store.Deed{
		{Tool: "send_draft", Summary: "Send draft to " + hostileWords + "@example.com: " + hostileWords, Outcome: "done", Changes: true},
		{Tool: "code_agent", Summary: "Code agent: changes turned down in /home/" + hostileWords, Outcome: "done"},
		{Tool: ActionsTool, Summary: "An action other programs may run was written: " + hostileWords, Outcome: "done"},
	} {
		if _, err := pat.DB.AddDeed(own); err != nil {
			t.Fatal(err)
		}
	}

	// And a call the office must approve: the request says what the card
	// says, for the approver; the log does not.
	res = asksToSend(t, pat, pat.Agent, hostileWords+"@example.com")
	if len(res.Pending) != 1 || res.Pending[0].WaitsFor != "Vera" {
		t.Fatalf("the card of the note: %+v", res.Pending)
	}

	if _, err := pat.Decide(ctx, res.Pending[0].ID, true); err != nil {
		t.Fatal(err)
	}

	round(pat)

	requests, _ := os.ReadDir(filepath.Join(w.folder, "approvals", "requests"))
	if len(requests) != 1 {
		t.Fatalf("%d requests in the folder", len(requests))
	}

	if raw, _ := os.ReadFile(filepath.Join(w.folder, "approvals", "requests", requests[0].Name())); !strings.Contains(string(raw), hostileWords) {
		t.Errorf("the request no longer says what the approver is to approve: %s", raw)
	}

	asked, err := admin.OfficeWaitingForMe()
	if err != nil || len(asked) != 1 {
		t.Fatalf("what waits for the administrator: %+v, %v", asked, err)
	}

	if _, err := admin.DecideOfficeRequest(asked[0].ID, true, "Fine: "+hostileWords); err != nil {
		t.Fatal(err)
	}

	round(pat, pat, admin)

	if ran.Load() != 1 {
		t.Fatalf("the note ran %d times", ran.Load())
	}

	// Every file of every log, byte by byte.
	logs, _ := os.ReadDir(filepath.Join(w.folder, "audit"))
	if len(logs) != 2 {
		t.Fatalf("%d logs in the folder", len(logs))
	}

	for _, f := range logs {
		raw, err := os.ReadFile(filepath.Join(w.folder, "audit", f.Name()))
		if err != nil {
			t.Fatal(err)
		}

		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if strings.Contains(strings.ToLower(line), strings.ToLower(hostileWords)) ||
				strings.Contains(line, "example.com") || strings.Contains(line, filepath.Dir(path)) {
				t.Errorf("%s carries something of a call:\n%s", f.Name(), line)
			}
		}
	}

	// And what is there instead: the name a tool runs by, how it ended and
	// the program's own sentence about that tool.
	mine, err := pat.OfficeLogs(seat.LogFilter{})
	if err != nil || len(mine) != 1 || !mine[0].Result.Intact {
		t.Fatalf("Pat's log: %+v, %v", mine, err)
	}

	type said struct{ what, outcome, summary string }

	have := map[said]int{}

	for _, l := range mine[0].Lines {
		if l.Kind == audit.Tool {
			have[said{l.What, l.Outcome, l.Summary}]++
		}
	}

	integrations, skills := "A tool of an integration.", "A skill."

	for want, times := range map[said]int{
		{"write_file", agent.DeedWaiting, tools.Plain("write_file", "en")}:        1,
		{"write_file", agent.DeedRefused, tools.Plain("write_file", "en")}:        1,
		{"todo", agent.DeedDone, tools.Plain("todo", "en")}:                       1,
		{store.CountedIntegration, agent.DeedDone, integrations}:                  1,
		{store.CountedSkill, agent.DeedDone, skills}:                              1,
		{"send_draft", "done", tools.Plain("send_draft", "en")}:                   1,
		{"code_agent", "done", "A decision about the code agent's changes."}:      1,
		{ActionsTool, "done", "The actions other programs may run were changed."}: 1,
		{"send_note", agent.DeedWaiting, ""}:                                      1,
		{"send_note", agent.DeedDone, ""}:                                         1,
	} {
		if want.summary == "" && want.what != "send_note" {
			t.Fatalf("the test has no sentence for %s", want.what)
		}

		if have[want] != times {
			t.Errorf("%d lines %+v, want %d", have[want], want, times)
		}
	}

	if t.Failed() {
		for _, l := range mine[0].Lines {
			t.Logf("%d %s %q %s %q", l.N, l.Kind, l.What, l.Outcome, l.Summary)
		}
	}
}

// Every tool the program has says a sentence of the program's in the log,
// under its own name; and the names the program records by itself do too.
func TestEveryToolHasItsOwnLineForTheOfficesLog(t *testing.T) {
	b := newOfficeWorld(t).brain()

	all := b.Agent.Registry.Callable()
	if len(all) < 60 {
		t.Fatalf("only %d tools to look at", len(all))
	}

	for _, tool := range all {
		name := tool.Name()

		what, line := OfficeLogLine(b.Agent.Registry, name)

		if _, counted := agent.CountedAs(tool); counted {
			if what == name || strings.Contains(line, name) {
				t.Errorf("%s is not the program's own name, and the log would carry it: %q, %q", name, what, line)
			}

			continue
		}

		if what != name || line == "" || line != tools.Plain(name, "en") {
			t.Errorf("%s in the log: %q, %q", name, what, line)
		}
	}

	own := []string{"code_agent", "move_to_spam", "send_draft", "put_it_back", ActionsTool, ConnectTool, SwitchTool, "allow_goal_installs"}

	for _, name := range append(own, otherprograms.Tools()...) {
		if what, line := OfficeLogLine(b.Agent.Registry, name); what != name || line == "" {
			t.Errorf("%s, which the program records itself, in the log: %q, %q", name, what, line)
		}
	}

	if what, line := OfficeLogLine(nil, "anything "+hostileWords); what != store.CountedIntegration || strings.Contains(line, hostileWords) {
		t.Errorf("a name nobody knows: %q, %q", what, line)
	}
}
