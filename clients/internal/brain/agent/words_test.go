package agent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/tools"
)

const friendlier = "Make this friendlier: I finished the report and sent it to Bob"

func toolsShown(req llm.Request) []string { return namesOf(req.Tools) }

/*
 * A text to be worked on is answered by writing. llama3.2:3b, shown its tools
 * beside "Make this friendlier: ...", answered four times out of four with a
 * card to rename or delete the conversation, or a call written as text (walks
 * of 2.0.9).
 */
func TestATextToBeWorkedOnIsAnsweredByWriting(t *testing.T) {
	for _, asked := range []string{friendlier, "Направи това по-приятелско: Завърших отчета и го изпратих на Борис."} {
		loop, db := newLoop(t, tools.Revise{}, tools.ReadFile{}, tools.WriteFile{})
		conv, _ := db.NewConversation("t")

		// The quick model's own notes for small talk are not for this.
		loop.Model = func(string) llm.Choice {
			return llm.Choice{Model: "small", Tools: true, Guidance: llm.SmallTalkGuidance}
		}

		model := &scripted{replies: []llm.Response{{Content: "Hi! I've finished the report and sent it to Bob."}}}

		res, err := loop.Run(context.Background(), conv, model, []llm.Message{{Role: llm.RoleUser, Content: asked}})
		if err != nil || res.Reply != "Hi! I've finished the report and sent it to Bob." {
			t.Fatalf("%q (%v)", res.Reply, err)
		}

		if shown := toolsShown(model.seen[0]); len(shown) != 0 {
			t.Errorf("%q: shown %v", asked, shown)
		}

		for _, m := range model.seen[0].Messages {
			if m.Content == llm.SmallTalkGuidance {
				t.Error("told that this is small talk")
			}
		}
	}
}

// A call that comes all the same is not carried out and not put to the
// person: the model is asked once more for the words, and then it is said.
func TestACallInsteadOfTheWordsIsNotCarriedOut(t *testing.T) {
	rename := llm.Response{ToolCalls: []llm.ToolCall{{Name: "change_this_conversation", Arguments: json.RawMessage(`{"action":"delete_this_conversation"}`)}}}
	inText := llm.Response{Content: `{"name":"change_this_conversation","parameters":{"action":"delete_this_conversation"}}`}
	broken := llm.Response{Content: `{"name":"change_this_conversation","parameters":{"action":"delete}`}

	for name, first := range map[string]llm.Response{"a call": rename, "a call in text": inText, "a broken call": broken, "nothing": {}} {
		loop, db := newLoop(t, tools.Revise{})
		conv, _ := db.NewConversation("t")
		model := &scripted{replies: []llm.Response{first, {Content: "Hi! The report is done and with Bob."}}}

		res, err := loop.Run(context.Background(), conv, model, []llm.Message{{Role: llm.RoleUser, Content: friendlier}})
		if err != nil || len(res.Pending) != 0 || len(res.Steps) != 0 || res.Reply != "Hi! The report is done and with Bob." {
			t.Errorf("%s: %+v (%v)", name, res, err)
		}

		// And twice is said, not hidden and not done.
		loop, db = newLoop(t, tools.Revise{})
		conv, _ = db.NewConversation("t")

		res, err = loop.Run(context.Background(), conv, &scripted{replies: []llm.Response{first, first, first}}, []llm.Message{{Role: llm.RoleUser, Content: friendlier}})
		if err != nil || len(res.Pending) != 0 || res.Rounds != 2 || !strings.Contains(res.Reply, "Asking again usually works") {
			t.Errorf("%s twice: %+v (%v)", name, res, err)
		}
	}
}

// JSON that was asked for is the answer, though it has a name in it.
func TestJSONThatWasAskedForIsShown(t *testing.T) {
	loop, db := newLoop(t, tools.Revise{})
	conv, _ := db.NewConversation("t")
	vera := `{"name": "Vera", "age": 41}`

	res, err := loop.Run(context.Background(), conv, &scripted{replies: []llm.Response{{Content: vera}}},
		[]llm.Message{{Role: llm.RoleUser, Content: "Turn this into a list of words and values in JSON: Vera is 41"}})
	if err != nil || res.Reply != vera {
		t.Errorf("%q (%v)", res.Reply, err)
	}
}

// What does want a tool is shown its tools, and one about words is not shown
// the one that deletes the conversation.
func TestARequestThatWantsAToolHasIt(t *testing.T) {
	for asked, want := range map[string][]string{
		"Shorten this and save it as roof.txt: The committee met on Tuesday": {"read_file", "write_file"},
		"Make it shorter":          {"read_file"},
		"Delete this conversation": {"change_this_conversation", "read_file"},
		"Изтрий този разговор":     {"change_this_conversation", "read_file"},
		"Say that again":           {"change_this_conversation", "read_file"},
		"What is in notes.txt?":    {"change_this_conversation", "read_file"},
	} {
		loop, db := newLoop(t, tools.Revise{}, tools.ReadFile{}, tools.WriteFile{})
		conv, _ := db.NewConversation("t")
		model := &scripted{}

		// Offered before in the conversation or not.
		for range 2 {
			if _, err := loop.Run(context.Background(), conv, model, []llm.Message{{Role: llm.RoleUser, Content: asked}}); err != nil {
				t.Fatal(err)
			}
		}

		for _, req := range model.seen {
			if got := toolsShown(req); !slices.Equal(got, want) {
				t.Errorf("%q: shown %v, want %v", asked, got, want)
			}
		}
	}
}

// What one message is not shown is there for the next one: the list of tools
// is kept from turn to turn, and nothing may be taken out of it for good.
func TestTheNextMessageHasItsToolsAgain(t *testing.T) {
	loop, db := newLoop(t, tools.Revise{}, tools.ReadFile{})
	loop.Unbounded = func() bool { return true } // then the list kept is the list given
	model := &scripted{}

	for _, asked := range []string{"What is in notes.txt?", "Make it shorter", friendlier, "Delete this conversation"} {
		conv, _ := db.NewConversation("t")

		if _, err := loop.Run(context.Background(), conv, model, []llm.Message{{Role: llm.RoleUser, Content: asked}}); err != nil {
			t.Fatal(err)
		}
	}

	if got := toolsShown(model.seen[3]); !slices.Equal(got, []string{"change_this_conversation", "read_file"}) {
		t.Errorf("shown %v", got)
	}
}

// Kept away means refused as well, and a job's step is left as it was.
func TestTheConversationIsNotChangedByAMessageAboutWords(t *testing.T) {
	remove := llm.Response{ToolCalls: []llm.ToolCall{{Name: "change_this_conversation", Arguments: json.RawMessage(`{"action":"delete_this_conversation"}`)}}}

	for asked, cards := range map[string]int{"Make it shorter": 0, "Delete this conversation": 1} {
		loop, db := newLoop(t, tools.Revise{})
		conv, _ := db.NewConversation("t")

		res, err := loop.Run(context.Background(), conv, &scripted{replies: []llm.Response{remove, {Content: "Here it is."}}},
			[]llm.Message{{Role: llm.RoleUser, Content: asked}})
		if err != nil || len(res.Pending) != cards {
			t.Errorf("%q: %+v (%v)", asked, res, err)
		}
	}

	loop, db := newLoop(t, tools.ReadFile{})
	conv, _ := db.NewConversation("t")
	model := &scripted{}

	if _, err := loop.RunBrief(context.Background(), conv, model, []llm.Message{{Role: llm.RoleUser, Content: friendlier}},
		Brief{WithTools: true, As: "writer", Asked: friendlier}); err != nil || len(toolsShown(model.seen[0])) != 1 {
		t.Errorf("a step was shown %v (%v)", toolsShown(model.seen[0]), err)
	}
}
