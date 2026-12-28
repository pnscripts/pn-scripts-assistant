package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/tools"
)

// lookAhead takes a number of days and says what it was handed.
type lookAhead struct {
	named string
	risk  tools.Risk
	got   *[]string
}

func (l lookAhead) Name() string      { return l.named }
func (lookAhead) Description() string { return "Look ahead." }
func (lookAhead) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"days":{"type":"integer"},"from":{"type":"string"}}}`)
}
func (l lookAhead) Risk() tools.Risk { return l.risk }
func (lookAhead) Summarize(raw json.RawMessage) string {
	return "Look: " + string(raw)
}

func (l lookAhead) Execute(_ context.Context, raw json.RawMessage) (string, error) {
	*l.got = append(*l.got, string(raw))

	var a struct{ Days int }

	return "looked", json.Unmarshal(raw, &a)
}

// A number in quotes and a call wrapped once more run the first time, by a
// tool's own name and by the merged one, and a card shows what will run.
func TestANearlyRightCallRunsTheFirstTime(t *testing.T) {
	for _, c := range []struct {
		name, args string
		risk       tools.Risk
	}{
		{"look_ahead", `{"days":"7"}`, tools.Safe},
		{"look_ahead", `{"name":"look_ahead","type":"function","parameters":{"days":"7"}}`, tools.Safe},
		{"diary", `{"action":"look","days":"7"}`, tools.Safe},
		{"diary", `{"parameters":{"action":"look","days":"7"}}`, tools.Safe},
		{"look_ahead", `{"arguments":{"days":"7"}}`, tools.Mutating},
	} {
		var got []string

		loop, db := newLoop(t, lookAhead{"look_ahead", c.risk, &got}, lookAhead{"other_one", tools.Safe, &got})
		loop.Registry.Merge(tools.Merged{Name: "diary", Lead: "The diary.", Parts: []tools.Part{
			{Tool: "other_one", Actions: []string{"other"}, Says: "x", Default: true}, {Tool: "look_ahead", Actions: []string{"look"}, Says: "y"}}})

		conv, _ := db.NewConversation("t")

		res, err := loop.Run(context.Background(), conv, &scripted{replies: []llm.Response{
			{ToolCalls: []llm.ToolCall{{Name: c.name, Arguments: json.RawMessage(c.args)}}}, {Content: "Nothing is on."}}},
			[]llm.Message{{Role: llm.RoleUser, Content: "what is on"}})
		if err != nil {
			t.Fatal(err)
		}

		if c.risk == tools.Mutating {
			if len(res.Pending) != 1 || res.Pending[0].Summary != `Look: {"days":7}` {
				t.Errorf("%s: the card says %+v", c.args, res.Pending)
			}

			continue
		}

		if len(res.Steps) != 1 || res.Steps[0].Failed || res.Steps[0].Tool != "look_ahead" || !strings.Contains(got[0], `"days":7`) || strings.Contains(got[0], "parameters") {
			t.Errorf("%s %s: %+v, handed %q", c.name, c.args, res.Steps, got)
		}
	}
}
