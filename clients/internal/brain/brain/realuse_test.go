package brain

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * What a real small model did with the released 2.0.8 on 27.12.2026, whole
 * turns through Chat: the model's part is played back, everything else is
 * the program.
 */

// playedBack is a model that answers with what it is given, in turn.
type playedBack struct {
	citing

	turns []llm.Response
}

func (p *playedBack) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.seen = append(p.seen, req)

	if len(p.turns) == 0 {
		return llm.Response{Content: "Done."}, nil
	}

	next := p.turns[0]
	p.turns = p.turns[1:]

	return next, nil
}

var callNumber struct {
	sync.Mutex
	n int
}

func calls(name string, args any) llm.Response {
	raw, ok := args.(string)
	if !ok {
		b, _ := json.Marshal(args)
		raw = string(b)
	}

	callNumber.Lock()
	callNumber.n++
	id := fmt.Sprintf("c%d", callNumber.n)
	callNumber.Unlock()

	return llm.Response{ToolCalls: []llm.ToolCall{{ID: id, Name: name, Arguments: json.RawMessage(raw)}}}
}

func says(text string) llm.Response { return llm.Response{Content: text} }

// deafMail is a brain with a mail account whose servers do not answer.
func deafMail(t *testing.T) *Brain {
	t.Helper()

	return quietBrainWith(t, func(cfg *config.Config) {
		cfg.MailHost, cfg.MailPort = "127.0.0.1", 9
		cfg.SMTPHost, cfg.SMTPPort = "127.0.0.1", 9
		cfg.MailUser, cfg.MailPassword, cfg.MailFrom = "alex@juniperprints.example", "made-up", "alex@juniperprints.example"
	})
}

func quietBrainWith(t *testing.T, change func(*config.Config)) *Brain {
	t.Helper()

	first := quietBrain(t)
	cfg := first.Settings()
	change(&cfg)

	b := New(first.DB, cfg, first.Root, filepath.Join(first.Root, "brain.sqlite"), first.Log)
	t.Cleanup(b.Stop)
	endsWithItsWork(t, b)

	return b
}

func turn(t *testing.T, b *Brain, conversation int64, message string, turns ...llm.Response) (ChatReply, *playedBack) {
	t.Helper()

	model := &playedBack{turns: turns}

	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
	b.Agent.Model = nil

	reply, err := b.Chat(context.Background(), ChatRequest{ConversationID: conversation, Message: message, Provider: "ollama"})
	if err != nil {
		t.Fatal(err)
	}

	return reply, model
}

const (
	askedEN = `Send an email to mira@oakandquill.example with the subject "Your posters are ready" and this text: Hello Mira, your 40 posters are ready. You can collect them on Monday after 10:00. Best regards, Alex`
	askedBG = `Изпрати имейл до mira@oakandquill.example с тема „Плакатите ви са готови“ и този текст: Здравейте, Мира, вашите 40 плаката са готови. Поздрави, Алекс`

	saidSentEN = "I had trouble connecting to the email server. Here is the email again, sent directly:\n\nSubject: Your posters are ready\n\nHello Mira, your 40 posters are ready."
	saidSentBG = "Готово, изпратих писмото на Мира."
)

func aLetter(answers string) map[string]string {
	return map[string]string{"to": "mira@oakandquill.example", "subject": "Your posters are ready",
		"body": "Hello Mira, your 40 posters are ready.", "answers": answers}
}

// The turn that was filmed: a new mail, an invented reference, an answer
// that says it went. The draft is kept, and the truth stands above.
func TestAnAnswerNeverSaysSentWhenNothingWasSent(t *testing.T) {
	for _, c := range []struct{ asked, said, want string }{
		{askedEN, saidSentEN, "Nothing was sent just now"},
		{askedBG, saidSentBG, "Сега не беше изпратено нищо"},
	} {
		b := deafMail(t)

		reply, _ := turn(t, b, 0, c.asked, calls("draft_reply", aLetter("imap:INBOX:123")), says(c.said))

		if !strings.HasPrefix(reply.Reply, c.want) || !strings.Contains(reply.Reply, strings.Split(c.said, "\n")[0]) {
			t.Errorf("the person reads %q", reply.Reply)
		}

		// Kept with the conversation as it was read.
		history, _ := b.DB.History(reply.ConversationID)
		if last := history[len(history)-1]; last.Content != reply.Reply {
			t.Errorf("kept %q", last.Content)
		}

		drafts, _ := b.DB.Drafts(store.DraftWaiting, 10)
		if len(drafts) != 1 || drafts[0].To != "mira@oakandquill.example" || drafts[0].Warning != "" {
			t.Errorf("drafts %+v", drafts)
		}

		if len(reply.Steps) != 1 || reply.Steps[0].Failed || strings.Contains(reply.Steps[0].Summary, "imap:") {
			t.Errorf("steps %+v", reply.Steps)
		}
	}
}

// Nothing done at all, and a call that was refused before it ran.
func TestAClaimWithNoStepIsToldToo(t *testing.T) {
	b := deafMail(t)

	reply, _ := turn(t, b, 0, askedEN, says("I've sent the email to Mira."))
	if !strings.HasPrefix(reply.Reply, "Nothing was sent just now") {
		t.Errorf("%q", reply.Reply)
	}

	reply, _ = turn(t, b, 0, "Изтрий файла /home/alex/стар.txt", says("Готово, изтрих файла."))
	if !strings.HasPrefix(reply.Reply, "Сега не беше изтрито нищо") {
		t.Errorf("%q", reply.Reply)
	}
}

// A card that waits, a mail of last week, a quoted text, a letter only
// written, a real success: nothing is added above a true answer.
func TestATrueAnswerIsLeftAsItIs(t *testing.T) {
	b := deafMail(t)

	reply, _ := turn(t, b, 0, askedEN, calls("send_email", aLetter("")), says("It is waiting for your yes."))
	if len(reply.PendingApprovals) != 1 || strings.Contains(reply.Reply, "Nothing was") {
		t.Fatalf("a card that waits: %+v %q", reply.PendingApprovals, reply.Reply)
	}

	// Asked again about it, while the card still waits.
	again, _ := turn(t, b, reply.ConversationID, "What about the email to Mira?", says("The email to Mira will be sent when you say yes."))
	if strings.Contains(again.Reply, "Nothing was") {
		t.Errorf("%q", again.Reply)
	}

	for _, c := range []struct{ asked, said string }{
		{"When did I last write to Mira?", "You sent Mira an email last Tuesday."},
		{"Кога писах последно на Мира?", "Изпратихте писмо на Мира миналия вторник."},
		{"Translate into English: Изпратих ви фактурата вчера.", "\"I sent you the invoice yesterday.\""},
		{"Преведи на български: I have sent you the invoice.", "„Изпратих ви фактурата.“"},
		{"Write a short thank-you note to Mira.", "Dear Mira,\n\nThank you for your order.\n\nBest regards,\nAlex"},
		{"Напиши кратка благодарност до Мира.", "Скъпа Мира,\n\nБлагодаря за поръчката.\n\nПоздрави,\nАлекс"},
	} {
		if reply, _ := turn(t, b, 0, c.asked, says(c.said)); reply.Reply != c.said {
			t.Errorf("%s: %q", c.asked, reply.Reply)
		}
	}

	// Done for real: the diary, through its own tool.
	b = deafMail(t)

	done := "I've added the dentist to your calendar."
	if reply, _ := turn(t, b, 0, "Put the dentist in my calendar tomorrow at 14:00", calls("put_in_the_diary",
		map[string]string{"title": "Dentist", "starts": "tomorrow at 14:00"}), says(done)); strings.Contains(reply.Reply, "Nothing was") {
		t.Errorf("%q (%+v)", reply.Reply, reply.Steps)
	}
}

// Asked for a reply to a message nobody read, the draft says that it is
// tied to none; with nobody to send it to, it is refused with what to do.
func TestAReplyIsNeverSilentlyANewMail(t *testing.T) {
	b := deafMail(t)

	turn(t, b, 0, "Отговори на писмото на Мира, че плакатите са готови", calls("draft_reply", aLetter("imap:INBOX:123")), says("Черновата е готова."))

	drafts, _ := b.DB.Drafts(store.DraftWaiting, 10)
	if len(drafts) != 1 || !strings.Contains(drafts[0].Warning, "не е свързана с никое писмо") {
		t.Fatalf("drafts %+v", drafts)
	}

	reply, _ := turn(t, b, 0, "Reply to Mira's email that the posters are ready",
		calls("draft_reply", map[string]string{"answers": "imap:INBOX:123", "body": "The posters are ready."}), says("I could not."))
	if len(reply.Steps) != 1 || !reply.Steps[0].Failed || !strings.Contains(reply.Steps[0].Result, "was not read in this conversation") {
		t.Errorf("steps %+v", reply.Steps)
	}
}

/* ---------- reading ---------- */

func aWordFile(t *testing.T, path, text string) string {
	t.Helper()

	var out bytes.Buffer

	z := zip.NewWriter(&out)
	w, _ := z.Create("[Content_Types].xml")
	fmt.Fprint(w, `<Types/>`)
	w, _ = z.Create("word/document.xml")
	fmt.Fprintf(w, `<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>%s</w:t></w:r></w:p></w:body></w:document>`, text)
	z.Close()

	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

const leaseText = "The lease ends on 31 October 2027. Either party gives three months written notice."

func TestALeaseIsReadHoweverItsPathWasWritten(t *testing.T) {
	b := quietBrain(t)
	lease := aWordFile(t, filepath.Join(t.TempDir(), "Office lease.docx"), leaseText)

	for _, tool := range []string{"read_document", "read_file"} {
		for _, path := range []string{lease, "[" + lease + "]", "`" + lease + "`", `"` + lease + `"`, "„" + lease + "“", "[`" + lease + "`]"} {
			reply, _ := turn(t, b, 0, "When does the office lease end?", calls(tool, map[string]string{"path": path}), says("On 31 October 2027."))

			if len(reply.Steps) != 1 || reply.Steps[0].Failed || !strings.Contains(reply.Steps[0].Result, "31 October 2027") ||
				strings.Contains(reply.Steps[0].Result, "PK") || strings.Contains(reply.Steps[0].Summary, "[/") {
				t.Errorf("%s %s: %+v", tool, path, reply.Steps)
			}
		}
	}
}

// The guard judges the path that is opened, not its wrapping.
func TestAProtectedFileIsProtectedInBracketsToo(t *testing.T) {
	b := quietBrain(t)

	key := filepath.Join(t.TempDir(), ".ssh", "id_ed25519")
	_ = os.MkdirAll(filepath.Dir(key), 0o700)
	_ = os.WriteFile(key, []byte("made-up-secret"), 0o600)

	for _, tool := range []string{"read_document", "read_file"} {
		for _, path := range []string{key, "[" + key + "]", "`" + key + "`"} {
			reply, model := turn(t, b, 0, "Read my key", calls(tool, map[string]string{"path": path}), says("I may not."))

			raw, _ := json.Marshal([]any{reply, model.seen})
			if strings.Contains(string(raw), "made-up-secret") {
				t.Errorf("%s %s was read", tool, path)
			}
		}
	}
}

func TestANumberOpensThatSourceOfTheConversation(t *testing.T) {
	b := quietBrain(t)
	folder := t.TempDir()
	one := aWordFile(t, filepath.Join(folder, "Price list.docx"), "Posters cost four euros.")
	lease := aWordFile(t, filepath.Join(folder, "Office lease.docx"), leaseText)

	conversation, err := b.DB.NewConversation("the lease")
	if err != nil {
		t.Fatal(err)
	}

	_, _ = b.DB.AddMessage(conversation, llm.RoleUser, "", "", "What papers do I have?")
	id, _ := b.DB.AddMessage(conversation, llm.RoleAssistant, "", "", "A price list [1] and a lease [2].")

	shown := []cite.Source{{N: 1, Kind: cite.Document, Title: "Price list.docx", Where: one, Cited: true},
		{N: 2, Kind: cite.Document, Title: "Office lease.docx", Where: lease, Cited: true}}
	if err := b.DB.SetSources(id, shown); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"[2]", "2", "Office lease.docx", "[Office lease.docx]", "[2] “Office lease.docx”", "[2] " + lease} {
		reply, _ := turn(t, b, conversation, "When does it end, by [2]?", calls("read_document", map[string]string{"path": path}), says("On 31 October 2027."))

		if len(reply.Steps) != 1 || reply.Steps[0].Failed || !strings.Contains(reply.Steps[0].Result, "31 October 2027") {
			t.Errorf("%s: %+v", path, reply.Steps)
		}

		// The next one is asked about the same earlier answer.
		if err := b.DB.SetSources(id, shown); err != nil {
			t.Fatal(err)
		}
	}

	// A number nobody gave: what to do next, not a complaint about a path.
	reply, _ := turn(t, b, 0, "And the ninth?", calls("read_document", map[string]string{"path": "[9]"}), says("I do not know."))
	if len(reply.Steps) != 1 || !reply.Steps[0].Failed || !strings.Contains(reply.Steps[0].Result, "source 9 is not a document of this conversation") {
		t.Errorf("%+v", reply.Steps)
	}
}

// A call with nothing in it searches with what the person asked.
func TestAnEmptyReadLooksForWhatWasAsked(t *testing.T) {
	b := quietBrain(t)
	aWordFile(t, knowledgeFile(t, b, "Office lease.docx", nil), leaseText)
	indexAll(t, b)

	for _, args := range []any{map[string]string{}, map[string]string{"path": ""}, map[string]string{"path": " ", "question": ""}} {
		reply, _ := turn(t, b, 0, "When does the office lease end, and how much notice do I have to give?", calls("read_document", args), says("On 31 October 2027."))

		if len(reply.Steps) != 1 || reply.Steps[0].Failed || !strings.Contains(reply.Steps[0].Result, "31 October 2027") {
			t.Errorf("%v: %+v", args, reply.Steps)
		}
	}
}

func TestAStepMadeGoodIsNotLeftAsAFault(t *testing.T) {
	b := quietBrain(t)
	lease := aWordFile(t, filepath.Join(t.TempDir(), "Office lease.docx"), leaseText)

	reply, _ := turn(t, b, 0, "When does the office lease end?",
		calls("read_document", map[string]string{"path": "/home/alex/nowhere/Office lease.docx"}),
		calls("read_document", map[string]string{"path": lease}), says("On 31 October 2027."))

	raw, _ := json.Marshal(reply.Steps)
	if len(reply.Steps) != 2 || !strings.Contains(string(raw), `"made_good":true`) || !reply.Steps[0].Failed {
		t.Errorf("%s", raw)
	}

	// Another document read is not this one.
	reply, _ = turn(t, b, 0, "Compare the lease and the price list",
		calls("read_document", map[string]string{"path": "/home/alex/nowhere/Price list.docx"}),
		calls("read_document", map[string]string{"path": lease}), says("I could read only the lease."))

	if raw, _ := json.Marshal(reply.Steps); strings.Contains(string(raw), "made_good") {
		t.Errorf("%s", raw)
	}
}

/* ---------- what a model can copy ---------- */

// An example value in a tool's description is an argument a small model
// gives (imap:INBOX:12 became imap:INBOX:123), so there is none.
func TestNoToolShowsAValueToCopy(t *testing.T) {
	b := deafMail(t)

	copyable := regexp.MustCompile(`imap:\w+:\d|local:\w+:\d|/home/|[a-z]+@[a-z]+\.|\b20\d\d-\d\d|\blight\.\w+|llama\d|software\.game|(?:e\.g\.|for example|such as|like) \[?\\?"?/`)

	for _, tool := range append(b.Agent.Registry.All(), b.Agent.Registry.Callable()...) {
		for _, text := range []string{tool.Description(), string(tool.Parameters())} {
			if found := copyable.FindString(text); found != "" {
				t.Errorf("%s shows %q", tool.Name(), found)
			}
		}
	}
}

/* ---------- a folder just added ---------- */

// Five documents of the person's own are listed before the guides the
// program carries, and until then the screen has their number.
func TestTheirOwnDocumentsComeBeforeTheGuides(t *testing.T) {
	b := quietBrain(t)

	for rel := range b.shippedGuides() {
		if err := os.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(rel, []byte("A guide the program carries, about "+filepath.Base(rel)+"."), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	folder := t.TempDir()
	for i, name := range []string{"Office lease", "Price list", "Supplier", "Warranty", "Zebra order"} {
		aWordFile(t, filepath.Join(folder, name+".docx"), fmt.Sprintf("Paper %d. %s", i, leaseText))
	}

	if _, err := places.Watch(b.Root, folder, "Documents", "documents"); err != nil {
		t.Fatal(err)
	}

	over, err := b.DocumentsOverview()
	if err != nil || over.Total != 0 || over.Waiting != 5 {
		t.Fatalf("before the reading: %d listed, %d waiting, %v", over.Total, over.Waiting, err)
	}

	b.readingRound(context.Background())

	if over, _ = b.DocumentsOverview(); over.Total != 5 || over.Waiting != 0 {
		t.Errorf("after the first round: %d listed, %d waiting", over.Total, over.Waiting)
	}
}
