package llm

import (
	"fmt"
	"slices"
	"testing"
)

/*
 * The template of llama3.2 opens the answer only behind a question or a tool's
 * result: with a note of the program at the very end nothing opened it, and
 * the model wrote the opening itself, so the person read "assistant" above
 * every answer (llama3.2:3b, 28.12.2026).
 */
func TestLlamaIsNotSentANoteAsTheLastWord(t *testing.T) {
	system, user, assistant := Message{Role: RoleSystem, Content: "persona"}, Message{Role: RoleUser, Content: "hi"}, Message{Role: RoleAssistant, Content: "I will."}
	note, other, result := Message{Role: RoleSystem, Content: "be brief"}, Message{Role: RoleSystem, Content: "be kind"}, Message{Role: RoleTool, Content: "three files"}

	for _, c := range []struct {
		name string
		sent []Message
		want []string
	}{
		{"a note after the question", []Message{system, user, note, other}, []string{"system persona", "system be brief", "system be kind", "user hi"}},
		{"a note after a result", []Message{system, user, assistant, result, note}, []string{"system persona", "user hi", "assistant I will.", "system be brief", "tool three files"}},
		{"a nudge after an answer", []Message{system, user, assistant, note}, []string{"system persona", "user hi", "assistant I will.", "user be brief"}},
		{"no note at the end", []Message{system, note, user}, []string{"system persona", "system be brief", "user hi"}},
		{"only notes", []Message{system, note}, []string{"system persona", "system be brief"}},
		{"nothing", nil, nil},
	} {
		for _, model := range []string{"llama3.2:3b", "llama3.2", "llama3.1:8b"} {
			var got []string
			for _, m := range ollamaMessagesOf(model, c.sent) {
				got = append(got, fmt.Sprintf("%s %s", m.Role, m.Content))
			}

			if !slices.Equal(got, c.want) {
				t.Errorf("%s, %s:\ngot  %q\nwant %q", c.name, model, got, c.want)
			}
		}
	}

	// The others open the answer themselves, and are sent what they were.
	if got := ollamaMessagesOf("qwen2.5-coder:7b", []Message{system, user, note}); got[2].Role != RoleSystem {
		t.Errorf("%+v", got)
	}
}
