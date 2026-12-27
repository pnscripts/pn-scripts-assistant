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
