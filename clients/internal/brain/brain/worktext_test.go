package brain

import (
	"context"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
)

// The words of a pasted text are not a request: "after that" in it started an
// automatic task, and "the game" was answered with where projects are switched
// on, before the model had seen "make this friendlier".
func TestThePastedTextIsNotARequestOfItsOwn(t *testing.T) {
	b := quietBrain(t)

	conv, err := b.DB.NewConversation("t")
	if err != nil {
		t.Fatal(err)
	}

	for _, off := range []bool{false, true} {
		b.Agent.Registry.Hide(off, "confirm_hire", "start_project")

		for _, said := range []string{
			"Make this friendlier: I finished the report, and after that I sent it to Bob so that he can read it",
			"Make this shorter: the game is on Friday and we need all of you there",
			"Направи това по-мило: завърших отчета и после го изпратих на Борис, така че всичко е готово",
		} {
			if request, forced, worth := b.worthPlanning(ChatRequest{Message: said}); worth {
				t.Errorf("%q started a task: %q (%v)", said, request, forced)
			}

			if reply, pending, handled := b.handleOrganising(context.Background(), conv, said); handled || len(pending) != 0 {
				t.Errorf("%q was answered %q", said, reply)
			}
		}
	}

	// What was asked for as a job is one, a text in it or not.
	for _, said := range []string{
		"Go through every file in my Documents folder and then tell me which are old",
		"As a task: make this friendlier: I finished the report",
	} {
		if _, _, worth := b.worthPlanning(ChatRequest{Message: said}); !worth {
			t.Errorf("%q is no longer a job", said)
		}
	}
}

// Such a message is given what it needs and no more: who is writing, the
// person's own rules, and how to work. The next one has everything again.
func TestAPastedTextIsSentWithAShortPersona(t *testing.T) {
	b := quietBrain(t)
	b.Agent.Model = nil

	model := &citing{reply: "Hi! The report is done and with Bob."}
	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)

	conv, _ := b.DB.NewConversation("rules")

	r := b.noticeRule("Never write the name Oak and Quill in capitals", conv)
	if r == nil {
		t.Fatal("no rule was proposed")
	}

	if _, err := b.DB.DecideRule(r.ID, true); err != nil {
		t.Fatal(err)
	}

	first, err := b.Chat(context.Background(), ChatRequest{Message: "Make this friendlier: I finished the report and sent it to Bob", Provider: "ollama"})
	if err != nil || first.Reply != "Hi! The report is done and with Bob." {
		t.Fatalf("%q (%v)", first.Reply, err)
	}

	if _, err := b.Chat(context.Background(), ChatRequest{ConversationID: first.ConversationID, Message: "What is on this computer?", Provider: "ollama"}); err != nil {
		t.Fatal(err)
	}

	sent := func(i int) string {
		var all []string
		for _, m := range model.seen[i].Messages {
			if m.Role == llm.RoleSystem {
				all = append(all, m.Content)
			}
		}

		return strings.Join(all, "\n")
	}

	if one := sent(0); len(one) > 1500 || strings.Contains(one, "ask_first") || strings.Contains(one, ThingsNow) ||
		!strings.Contains(one, "writing request") || !strings.Contains(one, "Oak and Quill in capitals") {
		t.Errorf("%d characters:\n%s", len(one), one)
	}

	if two := sent(1); !strings.Contains(two, "ask_first") || !strings.Contains(two, ThingsNow) || strings.Contains(two, "writing request") {
		t.Errorf("the next message was sent with:\n%s", two)
	}
}
