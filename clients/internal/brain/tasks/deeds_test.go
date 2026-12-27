package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/tools"
)

// deafPost is a mail server that does not answer.
type deafPost struct{}

func (deafPost) Name() string                     { return "send_email" }
func (deafPost) Description() string              { return "Send an email." }
func (deafPost) Parameters() json.RawMessage      { return json.RawMessage(`{"type":"object"}`) }
func (deafPost) Summarize(json.RawMessage) string { return "Send an email" }
func (deafPost) Risk() tools.Risk                 { return tools.Safe }

func (deafPost) Execute(context.Context, json.RawMessage) (string, error) {
	return "", errors.New("dial tcp 127.0.0.1:9: connect: connection refused")
}

// Nobody watches an automatic task, so what its step hands on says what was
// not done as an answer in a conversation does (review 022334da, finding 7).
func TestAStepOfATaskSaysWhatWasNotDone(t *testing.T) {
	send := llm.Response{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "send_email", Arguments: json.RawMessage(`{"to":"Mira","subject":"Note"}`)}}}

	sent := llm.Response{Content: "I've sent the email to Mira."}

	for name, c := range map[string]struct {
		replies []llm.Response
		want    string
	}{
		"tried and failed": {[]llm.Response{send, {Content: "I've sent the note to Mira."}}, "Not sent: Mira ("},
		"never tried":      {[]llm.Response{sent, sent, sent, sent}, "Nothing was sent in this answer."},
	} {
		model := &scripted{plan: `{"name":"A job","steps":[{"do":"send Mira the note","kind":"do"}]}`, replies: c.replies}
		conductor, db, _ := newConductor(t, model, deafPost{})
		conversation, _ := db.NewConversation("t")

		task, _, err := conductor.Take(context.Background(), conversation, "send Mira the note", "scripted", true)
		if err != nil {
			t.Fatal(err)
		}

		settled(t, db, task.ID)

		steps, _ := db.Steps(task.ID)
		if len(steps) == 0 || !strings.HasPrefix(steps[0].Answer, c.want) {
			t.Errorf("%s: %q by %s", name, steps[0].Answer, steps[0].Assignee)
		}
	}
}
