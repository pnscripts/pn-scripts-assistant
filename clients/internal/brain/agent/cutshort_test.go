package agent

import (
	"context"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
)

// An answer that its window ended says so, in the language asked in, instead
// of looking finished (second review of 2.0.8).
func TestAnAnswerCutAtItsWindowIsNotShownAsWhole(t *testing.T) {
	for said, want := range map[string]string{
		"Каква е неустойката по договора?": "Отговорът е прекъснат тук",
		"What is the penalty?": "The answer was cut off here",
	} {
		for _, written := range []string{"The penalty is one half", ""} {
			loop, db := newLoop(t)
			conv, _ := db.NewConversation("t")
			model := &scripted{replies: []llm.Response{{Content: written, OutOfRoom: true}}}

			res, err := loop.RunBrief(context.Background(), conv, model,
				[]llm.Message{{Role: llm.RoleUser, Content: said}}, Brief{WithTools: true})
			if err != nil || !strings.HasPrefix(res.Reply, written) || !strings.Contains(res.Reply, want) {
				t.Errorf("%q: %q (%v)", said, res.Reply, err)
			}
		}
	}
}

// A call that a small model wrote as text and did not get right is not an
// answer: both were shown as they are (llama3.2:3b, 27.12.2026).
func TestABrokenCallIsNotShownAsTheAnswer(t *testing.T) {
	for _, written := range []string{
		`{"name":"ask_first","parameters":{"question":"Who represents the provider?","options":["\"Duncan Penn\"],"recommended":0}}`,
		`{"name":"calculate_table","parameters{"path":"/a/Furniture contract.txt","sheet":"1"}}`,
	} {
		for said, want := range map[string]string{"Who represents them?": "tool call as text", "Кой ги представлява?": "написа като текст"} {
			loop, db := newLoop(t)
			conv, _ := db.NewConversation("t")

			res, err := loop.RunBrief(context.Background(), conv, &scripted{replies: []llm.Response{{Content: written}}},
				[]llm.Message{{Role: llm.RoleUser, Content: said}}, Brief{WithTools: true})
			if err != nil || strings.Contains(res.Reply, "{") || !strings.Contains(res.Reply, want) {
				t.Errorf("%q (%v)", res.Reply, err)
			}
		}
	}

	// JSON that somebody asked for stays.
	if got := presentable(`{"name": "Vera", "arguments": 3`); got == "" {
		t.Error("a person's own JSON was hidden")
	}
}
