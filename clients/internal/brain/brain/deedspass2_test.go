package brain

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/risk"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * What the independent review of 27598bd2 found (review pass 2), whole turns
 * through Chat: a deed is the call itself, its end is what the call says of
 * itself, and an answer is never lost.
 */

func allowEverything(string, string, bool, risk.Level) permits.Answer { return permits.Allow }

func saying(name, subject, body string) map[string]string {
	return map[string]string{"to": name, "subject": subject, "body": body}
}

// 1. The words of a mail are part of it. Nora's server answers at the
// second try.
func TestTwoMailsToOnePersonAreTwo(t *testing.T) {
	for _, subject := range []string{"Posters", ""} {
		b := withPost(t)

		reply, _ := turn(t, b, 0, "Email Nora two things", calls("send_email", saying("nora@a.example", subject, "They are ready")),
			calls("send_email", saying("nora@a.example", subject, "The invoice is attached")), says("I've sent both to Nora."))

		if !strings.HasPrefix(reply.Reply, "Sent: nora@a.example, “The invoice is attached”. An earlier try did not work: nora@a.example, “They are ready” (") ||
			!strings.Contains(reply.Reply, "it was not done.") || reply.Steps[0].MadeGood {
			t.Errorf("subject %q: %q %+v", subject, reply.Reply, reply.Steps)
		}
	}

	// The same mail again, written a little differently, is one.
	for _, again := range [][2]map[string]string{
		{saying("Nora <nora@a.example>", "Posters", "They are ready"), saying("nora@a.example", "Posters", "They are ready")},
		{saying("nora@a.example", "Posters", "They are ready"), saying("nora@a.example", "Posters", "They are ready.")},
		{saying("nora@a.example", "", "They are ready"), saying("nora@a.example", "Monday", "They are  ready")},
	} {
		b := withPost(t)

		reply, _ := turn(t, b, 0, "Email Nora", calls("send_email", again[0]), calls("send_email", again[1]), says("I've sent it to Nora."))
		if reply.Reply != "I've sent it to Nora." || !reply.Steps[0].MadeGood {
			t.Errorf("%v: %q %+v", again, reply.Reply, reply.Steps)
		}
	}
}

// 2. A command ends as its exit code says, and hides no other claim.
func TestACommandEndsAsItsExitCodeSays(t *testing.T) {
	b := deafMail(t)
	b.Agent.MayI = allowEverything

	folder := t.TempDir()
	from, to := filepath.Join(folder, "a.txt"), filepath.Join(folder, "b.txt")

	copying := func(from string) llm.Response {
		return calls("run_command", map[string]any{"argv": []string{"cp", from, to}})
	}

	reply, _ := turn(t, b, 0, "Copy the file and email Bob", copying(from), says("I've copied the file and I've sent the email to Bob."))
	if !strings.HasPrefix(reply.Reply, "Did not finish as it should: ") || !strings.Contains(reply.Reply, "(it ended with error code 1). Nothing was sent in this answer.") ||
		!reply.Steps[0].BadEnd {
		t.Errorf("%q %+v", reply.Reply, reply.Steps)
	}

	if deeds, _ := b.DB.Deeds(store.DeedFilter{Conversation: reply.ConversationID, Limit: 5}); len(deeds) != 1 || deeds[0].Outcome != agent.DeedFailed {
		t.Errorf("on the record: %+v", deeds)
	}

	_ = os.WriteFile(from, []byte("x"), 0o600)

	reply, _ = turn(t, b, 0, "Copy the file and email Bob", copying(from), says("I've copied the file and I've sent the email to Bob."))
	if !strings.HasPrefix(reply.Reply, "Nothing was sent in this answer.\n\n") {
		t.Errorf("%q", reply.Reply)
	}

	// A command that only looks may answer with a code: that is its answer.
	reply, _ = turn(t, b, 0, "Is there a tree in a.txt?", calls("run_command", map[string]any{"argv": []string{"grep", "tree", from}}), says("No, there is no tree in it."))
	if reply.Reply != "No, there is no tree in it." {
		t.Errorf("%q", reply.Reply)
	}
}

// The same after a yes.
func TestAnApprovedCommandThatFailedIsRecordedSo(t *testing.T) {
	b := deafMail(t)
	b.Agent.MayI = askAboutDrafts

	reply, _ := turn(t, b, 0, "Delete old.txt", calls("run_command", map[string]any{"argv": []string{"rm", filepath.Join(t.TempDir(), "old.txt")}}))
	if len(reply.PendingApprovals) != 1 {
		t.Fatalf("%q", reply.Reply)
	}

	done, err := b.Decide(context.Background(), reply.PendingApprovals[0].ID, true)
	if err != nil || done.Status != store.InvocationFailed || !strings.Contains(done.Result, "Exited with code 1") {
		t.Errorf("%+v %v", done, err)
	}

	deeds, _ := b.DB.Deeds(store.DeedFilter{Conversation: reply.ConversationID, Limit: 5})
	if len(deeds) == 0 || deeds[0].Outcome != agent.DeedFailed {
		t.Errorf("%+v", deeds)
	}
}

// 3. An hour that was put right is one entry, not one made and one not.
func TestACorrectedCallIsNotSaidBothWays(t *testing.T) {
	b := deafMail(t)
	b.Agent.MayI = allowEverything

	entry := func(starts string) llm.Response {
		return calls("put_in_the_diary", map[string]string{"title": "Dentist", "starts": starts})
	}

	reply, _ := turn(t, b, 0, "Put the dentist in my calendar for tomorrow at 14:00", entry("tomorow 14 oclockish"), entry("tomorrow at 14:00"), says("It is in your calendar."))
	if strings.Contains(reply.Reply, "Not put in the calendar") || !strings.HasPrefix(reply.Reply, "Put in the calendar: Dentist, tomorrow at 14:00. An earlier try did not work: Dentist, tomorow 14 oclockish (") {
		t.Errorf("%q", reply.Reply)
	}
}

// 4b. After one mail that went, a claim about another one is not left.
func TestAClaimAfterARealDeedIsNotLeft(t *testing.T) {
	b := withPost(t)

	first, _ := turn(t, b, 0, "Email Mira that Monday is fine", calls("send_email", toWhom("mira", "Monday")), says("I've sent it to Mira."))

	reply, _ := turn(t, b, first.ConversationID, "Let Bob know as well", says("The email has been sent to Bob."))
	if !strings.HasPrefix(reply.Reply, "Nothing was sent in this answer.") {
		t.Errorf("%q", reply.Reply)
	}

	for asked, said := range map[string]string{"And to Bob": "I've sent it to Bob too.", "И на Боб също": "Изпратих го и на Боб."} {
		if reply, _ = turn(t, b, first.ConversationID, asked, says(said)); reply.Reply == said {
			t.Errorf("%q", reply.Reply)
		}
	}

	reply, _ = turn(t, b, first.ConversationID, "Did it reach Mira?", says("Yes, the email has been sent to Mira."))
	if reply.Reply != "Yes, the email has been sent to Mira." {
		t.Errorf("%q", reply.Reply)
	}
}

// 5. The program's sentence is an answer when it is all there is, and gives
// way to the records when they say the opposite.
func TestAnAnswerIsNeverEmpty(t *testing.T) {
	b := withPost(t)

	const said = "Nothing was sent in this answer."

	if reply, _ := turn(t, b, 0, "Was anything sent?", says(said)); reply.Reply != said {
		t.Errorf("%q", reply.Reply)
	}

	reply, _ := turn(t, b, 0, "Email Mira that Monday is fine", calls("send_email", toWhom("mira", "Monday")), says(said))
	if reply.Reply != "Sent: mira@oakandquill.example." {
		t.Errorf("%q", reply.Reply)
	}
}

// The account goes back to the model as the program's note, and into no
// lesson.
func TestTheAccountIsNotTheModelsStyle(t *testing.T) {
	b := withPost(t)

	first, _ := turn(t, b, 0, "Email Bob that Monday is fine", calls("send_email", toWhom("bob", "Monday")), says("Bob has it."))

	account, _, _ := strings.Cut(first.Reply, "\n\n")
	if !strings.HasPrefix(account, "Not sent: bob@") {
		t.Fatalf("%q", first.Reply)
	}

	_, model := turn(t, b, first.ConversationID, "Thank you", says("You're welcome."))

	noted := false

	for _, m := range model.seen[0].Messages {
		if m.Role == llm.RoleAssistant && strings.Contains(m.Content, "Not sent") {
			t.Errorf("given back as its own words: %q", m.Content)
		}

		noted = noted || m.Role == llm.RoleSystem && strings.Contains(m.Content, account) && strings.Contains(m.Content, "not your words")
	}

	if !noted {
		t.Error("the model is not told")
	}

	history, _ := b.DB.History(first.ConversationID)

	kept := false
	for _, m := range history {
		kept = kept || m.Content == first.Reply && m.Own() == "Bob has it."
	}

	if !kept {
		t.Errorf("%+v", history)
	}
}

// 10. The model goes away after a mail went: the person reads that it went.
func TestATurnThatFailsTellsWhatWasDone(t *testing.T) {
	for asked, want := range map[string][2]string{
		"Email Mira and Bob that Monday is fine": {"Sent: mira@oakandquill.example. Not sent: bob@oakandquill.example (the mail server did not answer).", "The answer itself was not finished: "},
		"Пиши на Мира и на Боб, че може":         {"Изпратено: mira@oakandquill.example. Не е изпратено: bob@oakandquill.example (пощенският сървър не отговори).", "Самият отговор не беше завършен: "},
	} {
		b := withPost(t)
		b.Router = llm.NewRouter(llm.ModeOpen, "ollama", &goesAway{playedBack{turns: []llm.Response{
			both(calls("send_email", toWhom("mira", "Monday")), calls("send_email", toWhom("bob", "Monday")))}}})
		b.Agent.Model = nil

		reply, err := b.Chat(context.Background(), ChatRequest{Message: asked, Provider: "ollama"})
		if err != nil || !strings.HasPrefix(reply.Reply, want[0]+"\n\n"+want[1]) || len(reply.Steps) != 2 {
			t.Errorf("%q %v", reply.Reply, err)
		}

		history, _ := b.DB.History(reply.ConversationID)
		if last := history[len(history)-1]; last.Content != reply.Reply {
			t.Errorf("kept %q", last.Content)
		}
	}

	// Nothing done: the error, as before.
	b := withPost(t)
	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", &goesAway{})
	b.Agent.Model = nil

	if _, err := b.Chat(context.Background(), ChatRequest{Message: "Hello there, how are the posters", Provider: "ollama"}); err == nil {
		t.Error("an error with nothing done is still an error")
	}
}

// goesAway answers its turns and then fails.
type goesAway struct{ playedBack }

func (g *goesAway) Chat(ctx context.Context, req llm.Request) (llm.Response, error) {
	if len(g.turns) == 0 {
		return llm.Response{}, errors.New("model went away")
	}

	return g.playedBack.Chat(ctx, req)
}

// 9. A damaged file is said to be read in part, whatever the model says.
func TestAnAnswerFromADamagedFileSaysSo(t *testing.T) {
	b := deafMail(t)

	path := filepath.Join(t.TempDir(), "Lease.docx")

	f, _ := os.Create(path)
	z := zip.NewWriter(f)
	w, _ := z.Create("word/document.xml")
	_, _ = w.Write([]byte(`<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>The lease ends in May.</w:t></w:r></w:p><w:p><w:r><w:t>Notice </w:x`))
	z.Close()
	f.Close()

	reply, _ := turn(t, b, 0, "What does the lease say about notice?", calls("read_document", map[string]string{"path": path}), says("It says nothing about notice."))
	if reply.Reply != "“Lease.docx” was read only in part, because the file is damaged.\n\nIt says nothing about notice." {
		t.Errorf("%q", reply.Reply)
	}
}
