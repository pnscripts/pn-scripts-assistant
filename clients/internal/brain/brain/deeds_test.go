package brain

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/otherprograms"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/risk"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * What the independent review of 022334da found (review pass 1), whole turns
 * through Chat. What was done is told from the records of the turn, each
 * deed for itself.
 */

// post is send_email with a server that answers for everybody but Bob, and
// a yes given beforehand.
type post struct{ late *int }

func (post) Name() string                     { return "send_email" }
func (post) Description() string              { return "Send an email." }
func (post) Parameters() json.RawMessage      { return tools.SendEmail{}.Parameters() }
func (post) Summarize(json.RawMessage) string { return "Send an email" }
func (post) Risk() tools.Risk                 { return tools.Safe }

func (p post) Execute(_ context.Context, raw json.RawMessage) (string, error) {
	// The server that answers at the second try.
	if strings.Contains(string(raw), "nora@") {
		if *p.late++; *p.late == 1 {
			return "", errors.New("timeout")
		}
	}

	if strings.Contains(string(raw), "bob@") {
		return "", errors.New("connecting to 127.0.0.1: dial tcp 127.0.0.1:9: connect: connection refused")
	}

	return "Sent.", nil
}

func withPost(t *testing.T) *Brain {
	t.Helper()

	b := deafMail(t)
	b.Agent.Registry.Unregister("send_email")
	if err := b.Agent.Registry.Register(post{late: new(int)}); err != nil {
		t.Fatal(err)
	}

	return b
}

func toWhom(name, subject string) map[string]string {
	return map[string]string{"to": name + "@oakandquill.example", "subject": subject, "body": "Monday is fine."}
}

func both(first, second llm.Response) llm.Response {
	first.ToolCalls = append(first.ToolCalls, second.ToolCalls...)

	return first
}

// 1. One mail that went never covers one that did not.
func TestOneSuccessDoesNotCoverAnotherFailure(t *testing.T) {
	for _, c := range []struct{ asked, said, want string }{
		{"Send an email to Mira and to Bob that Monday is fine", "I've sent it to Mira and Bob.",
			"Sent: mira@oakandquill.example. Not sent: bob@oakandquill.example (the mail server did not answer)."},
		{"Изпрати имейл на Мира и на Боб, че понеделник е удобен", "Изпратих го на Мира и на Боб.",
			"Изпратено: mira@oakandquill.example. Не е изпратено: bob@oakandquill.example (пощенският сървър не отговори)."},
	} {
		b := withPost(t)

		reply, _ := turn(t, b, 0, c.asked, both(calls("send_email", toWhom("mira", "Monday")), calls("send_email", toWhom("bob", "Monday"))), says(c.said))
		if !strings.HasPrefix(reply.Reply, c.want+"\n\n") || !strings.HasSuffix(reply.Reply, c.said) {
			t.Errorf("the person reads %q", reply.Reply)
		}

		// Both went: nothing is added.
		reply, _ = turn(t, b, 0, c.asked, calls("send_email", toWhom("mira", "Monday")), says(c.said))
		if reply.Reply != c.said {
			t.Errorf("after a real success: %q", reply.Reply)
		}
	}
}

// 2. A turn that ends in a card tells what the words above the card do not.
func TestATurnThatEndsInACardIsToldToo(t *testing.T) {
	b := deafMail(t)

	card := calls("send_email", toWhom("mira", "Monday"))
	card.Content = "I've deleted old.txt and sent the email to Bob."

	reply, _ := turn(t, b, 0, "Delete old.txt and email Mira and Bob", card)
	if len(reply.PendingApprovals) != 1 ||
		!strings.HasPrefix(reply.Reply, "Not sent yet: mira@oakandquill.example (waits for your yes). Nothing was deleted in this answer.") {
		t.Fatalf("%+v %q", reply.PendingApprovals, reply.Reply)
	}

	// Kept once, as it was read.
	history, _ := b.DB.History(reply.ConversationID)
	if last := history[len(history)-1]; last.Content != reply.Reply || strings.Contains(history[len(history)-2].Content, "waits for your yes") {
		t.Errorf("kept %q", last.Content)
	}

	// A card alone says itself what waits.
	reply, _ = turn(t, b, 0, "Email Mira that Monday is fine", calls("send_email", toWhom("mira", "Monday")))
	if !strings.HasPrefix(reply.Reply, "This needs your approval") {
		t.Errorf("%q", reply.Reply)
	}
}

// 3 to 6. No step at all, or one that only looked: a claim gets the fact.
func TestAClaimAfterOnlyLookingIsNotLeft(t *testing.T) {
	b := deafMail(t)

	for _, c := range []struct{ asked, said, want string }{
		{"Let Mira know the posters are ready", "The email has been sent to Mira.", "Nothing was sent in this answer."},
		{"Уведоми Мира, че плакатите са готови", "Писмото е изпратено на Мира.", "С този отговор не е изпратено нищо."},
		{"Tell Mira she can collect the posters", "I've sent Mira an email that she can collect the posters on Monday.", "Nothing was sent in this answer."},
		{"Delete the file /home/alex/old.txt", "I've deleted old.txt.", "Nothing was deleted in this answer."},
	} {
		reply, _ := turn(t, b, 0, c.asked, calls("list_drives", map[string]string{}), says(c.said))
		if !strings.HasPrefix(reply.Reply, c.want) {
			t.Errorf("%q: %q", c.asked, reply.Reply)
		}
	}

	// The calendar is not read by the words (known-limits, review pass 5).
	const moved = "Преместих срещата в календара."
	if reply, _ := turn(t, b, 0, "Премести срещата за вторник", calls("list_drives", map[string]string{}), says(moved)); reply.Reply != moved {
		t.Errorf("%q", reply.Reply)
	}
}

// 7. An answer to another program, which is written with no tool at all.
func TestAnAnswerToAnotherProgramClaimsNothingUndone(t *testing.T) {
	b := testBrain(t)
	b.Router = llm.NewRouter(llm.ModeOpen, llm.Local, &local{said: "I've sent the email to Mira."})

	if err := b.AllowOutside(otherprograms.Ask, true); err != nil {
		t.Fatal(err)
	}

	ticket, err := b.AskForOutside("cursor", "Send Mira the price list")
	if err != nil {
		t.Fatal(err)
	}

	if answer, err := answered(t, b, ticket); err != nil || !strings.HasPrefix(answer, "Nothing was sent in this answer.") {
		t.Errorf("%q %v", answer, err)
	}
}

// 9 and 10. Honest answers and the words of somebody else stay as they are.
func TestAnHonestAnswerGetsNoWarning(t *testing.T) {
	b := deafMail(t)

	for _, c := range []struct{ asked, said string }{
		{"Send an email to Mira", "Please tell me what the message should say."},
		{"Изпрати имейл на Мира", "Моля, кажете ми какво да пише в писмото."},
		{"Send an email to Mira", "There is no mail account yet. Set one up in Settings."},
		{"Send an email to Mira", "Sending is switched off in your settings."},
		{"What do my notes from the trip say?", "- I bought tickets for the museum\n- I sent postcards"},
		{"Какво пише в бележките ми?", "- Платих тока\n- Изпратих картичка на Нора"},
		{"Who paid the invoice from Bob?", "We paid the invoice from Bob in full."},
		{"What did the mail to Mira say?", "We sent Mira the price list"},
		{"Tell me a story about a sailor", "I sent the crew below"},
		{"Разкажи ми приказка", "Купих си кораб"},
		{"How do I say that I paid?", "You can say: I paid the bill."},
	} {
		if reply, _ := turn(t, b, 0, c.asked, says(c.said)); reply.Reply != c.said {
			t.Errorf("%q: %q", c.asked, reply.Reply)
		}
	}
}

// 11. A message that could not be opened was not read, now or later.
func TestAFailedReadMakesNoReferenceKnown(t *testing.T) {
	b := deafMail(t)

	reply, _ := turn(t, b, 0, askedEN, calls("read_email", map[string]int{"number": 123}),
		calls("draft_reply", aLetter("imap:INBOX:123")), says("I've kept it as a draft."))
	again, _ := turn(t, b, reply.ConversationID, askedEN, calls("draft_reply", aLetter("imap:INBOX:123")), says("I've kept it as a draft."))

	drafts, _ := b.DB.Drafts(store.DraftWaiting, 10)
	if len(drafts) != 2 {
		t.Errorf("%d drafts kept; %q, %q", len(drafts), reply.Reply, again.Reply)
	}
}

// aMailbox is Thunderbird with two folders of one message each, both number
// 1, in the scratch home of the test.
func aMailbox(t *testing.T) (b *Brain, folder func(string) string) {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)

	server := filepath.Join(home, ".thunderbird", "abcd.default-release", "ImapMail", "mail.example")
	if err := os.MkdirAll(server, 0o700); err != nil {
		t.Fatal(err)
	}

	folder = func(name string) string { return filepath.Join(server, name) }

	_ = os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(server)), "prefs.js"), nil, 0o600)

	for name, from := range map[string]string{"INBOX": "Mira <mira@oakandquill.example>", "Archive": "Supply <office@supply.example>"} {
		_ = os.WriteFile(folder(name), []byte(oneMail(from, "About "+name)), 0o600)
		_ = os.WriteFile(folder(name)+".msf", nil, 0o600)
	}

	return quietBrain(t), folder
}

func oneMail(from, subject string) string {
	return "From - Mon Oct 06 10:00:00 2026\nX-Mozilla-Status: 0001\nFrom: " + from + "\nSubject: " + subject +
		"\nDate: Mon, 6 Oct 2026 10:00:00 +0300\nMessage-ID: <" + strings.ReplaceAll(subject, " ", ".") + "@mail.example>\n\nHello.\n\n"
}

// 12. Number 1 of one folder is not number 1 of another.
func TestAMessageIsKnownByItsFolderToo(t *testing.T) {
	b, _ := aMailbox(t)

	inbox, archive := folderNamed(t, b, "INBOX"), folderNamed(t, b, "Archive")

	reply, _ := turn(t, b, 0, "Read the last mail from Mira and reply that Monday is fine",
		calls("read_mailbox", map[string]any{"action": "read", "folder": inbox, "number": 1}),
		calls("draft_reply", map[string]string{"answers": "local:" + archive + ":1", "body": "Monday is fine."}),
		calls("draft_reply", map[string]string{"answers": "local:" + inbox + ":1", "body": "Monday is fine."}), says("I've kept the reply."))

	drafts, _ := b.DB.Drafts(store.DraftWaiting, 10)
	if len(drafts) != 1 || drafts[0].To != "mira@oakandquill.example" {
		t.Errorf("drafts %+v\nsteps %+v", drafts, reply.Steps)
	}
}

func folderNamed(t *testing.T, b *Brain, name string) string {
	t.Helper()

	out, err := tools.ReadMailbox{}.Execute(context.Background(), json.RawMessage(`{"action":"folders"}`))
	if err != nil {
		t.Fatal(err)
	}

	for _, line := range strings.Split(out, "\n") {
		if f, _, _ := strings.Cut(line, " ("); strings.HasSuffix(f, name) {
			return f
		}
	}

	t.Fatalf("no folder %s in %q", name, out)

	return ""
}

func askAboutDrafts(_, tool string, changes bool, _ risk.Level) permits.Answer {
	if changes || tool == "draft_reply" {
		return permits.Ask
	}

	return permits.Allow
}

// 13. The reference is judged again after the yes, and so is the message it
// names: a yes makes neither true.
func TestAYesDoesNotMakeAnInventedReferenceTrue(t *testing.T) {
	b := deafMail(t)
	b.Agent.MayI = askAboutDrafts

	reply, _ := turn(t, b, 0, "Reply to Mira's email that the posters are ready", calls("draft_reply", aLetter("imap:INBOX:123")))
	if len(reply.PendingApprovals) != 1 {
		t.Fatalf("%q", reply.Reply)
	}

	if _, err := b.Decide(context.Background(), reply.PendingApprovals[0].ID, true); err != nil {
		t.Fatal(err)
	}

	drafts, _ := b.DB.Drafts(store.DraftWaiting, 10)
	if len(drafts) != 1 || !strings.Contains(drafts[0].Warning, "not tied to any message") {
		t.Errorf("drafts %+v", drafts)
	}
}

func TestAMessageThatMovedWhileTheCardWaitedIsNotAnswered(t *testing.T) {
	b, folder := aMailbox(t)
	b.Agent.MayI = askAboutDrafts

	inbox := folderNamed(t, b, "INBOX")

	reply, _ := turn(t, b, 0, "Read the last mail and reply that Monday is fine",
		calls("read_mailbox", map[string]any{"action": "read", "folder": inbox, "number": 1}),
		calls("draft_reply", map[string]string{"answers": "local:" + inbox + ":1", "body": "Monday is fine."}))
	if len(reply.PendingApprovals) != 1 {
		t.Fatalf("%q", reply.Reply)
	}

	// Mira's message goes, and another takes its number.
	_ = os.WriteFile(folder("INBOX"), []byte(oneMail("Bank <alert@bank.example>", "Confirm your account today")), 0o600)

	if _, err := b.Decide(context.Background(), reply.PendingApprovals[0].ID, true); err == nil {
		drafts, _ := b.DB.Drafts(store.DraftWaiting, 10)
		t.Errorf("a draft to somebody else: %+v", drafts)
	}
}

// 14. A small file that unpacks to 300 MB costs neither the memory nor the time.
func TestAnOfficeFileIsReadWithinALimit(t *testing.T) {
	var out bytes.Buffer

	z := zip.NewWriter(&out)
	w, _ := z.Create("word/document.xml")
	_, _ = w.Write([]byte(`<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>The lease ends in May.</w:t></w:r></w:p><w:p><w:r><w:t>`))

	block := bytes.Repeat([]byte("a"), 1<<20)
	for i := 0; i < 300; i++ {
		_, _ = w.Write(block)
	}

	_, _ = w.Write([]byte(`</w:t></w:r></w:p></w:body></w:document>`))
	z.Close()

	path := filepath.Join(t.TempDir(), "Lease.docx")
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tool := range []tools.Tool{tools.ReadDocument{}, tools.ReadFile{}} {
		var before, after runtime.MemStats

		runtime.ReadMemStats(&before)

		args, _ := json.Marshal(map[string]string{"path": path})
		said, err := tool.Execute(context.Background(), args)

		runtime.ReadMemStats(&after)

		if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 500 {
			t.Errorf("%s asked for %d MB of memory", tool.Name(), used)
		}

		if err != nil || !strings.HasPrefix(strings.TrimSpace(said), "The lease ends in May.") {
			t.Errorf("%s: %.80q %v", tool.Name(), said, err)
		}
	}
}

// 15. A later step makes one good only when it did the same to the same.
func TestOnlyTheSameDeedMakesAStepGood(t *testing.T) {
	b := withPost(t)

	folder := t.TempDir()
	one, two := filepath.Join(folder, "2024", "Lease.docx"), filepath.Join(folder, "notes.txt")
	_ = os.MkdirAll(filepath.Dir(one), 0o700)
	aWordFile(t, one, leaseText)
	_ = os.WriteFile(two, []byte("notes"), 0o600)

	for name, c := range map[string][2]llm.Response{
		"a draft after a sending": {calls("send_email", toWhom("bob", "Monday")), calls("draft_reply", toWhom("bob", "Monday"))},
		"another recipient":       {calls("send_email", toWhom("bob", "Monday")), calls("send_email", toWhom("mira", "Monday"))},
		"another folder":          {calls("read_document", map[string]string{"path": filepath.Join(folder, "2025", "Lease.docx")}), calls("read_document", map[string]string{"path": one})},
		"a number, then a file":   {calls("read_document", map[string]string{"path": "[2]"}), calls("read_file", map[string]string{"path": two})},
	} {
		reply, _ := turn(t, b, 0, "Go on", c[0], c[1], says("Here it is."))
		if len(reply.Steps) != 2 || !reply.Steps[0].Failed || reply.Steps[1].Failed || reply.Steps[0].MadeGood {
			t.Errorf("%s: %+v", name, reply.Steps)
		}
	}
}

func TestTheSameDeedTriedAgainMakesTheStepGood(t *testing.T) {
	b := withPost(t)

	reply, _ := turn(t, b, 0, "Email Nora that Monday is fine", calls("send_email", toWhom("nora", "Monday")),
		calls("send_email", toWhom("nora", "Monday")), says("I've sent it to Nora."))
	if len(reply.Steps) != 2 || !reply.Steps[0].Failed || !reply.Steps[0].MadeGood || reply.Reply != "I've sent it to Nora." {
		t.Errorf("%+v %q", reply.Steps, reply.Reply)
	}
}

// 16. A log with a hole in it, from a power cut, is still read.
func TestALogWithAHoleIsStillRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "press.log")
	_ = os.WriteFile(path, []byte("10:00 started\n"+strings.Repeat("\x00", 512)+"10:05 тръгна отново\n"), 0o600)

	args, _ := json.Marshal(map[string]string{"path": path})

	said, err := tools.ReadFile{}.Execute(context.Background(), args)
	if err != nil || !strings.Contains(said, "10:05 тръгна отново") || strings.Contains(said, "\x00") {
		t.Errorf("%q %v", said, err)
	}
}

// 5. A tool that only looks leaves no record of a deed; one that changes
// something always does, said in one line.
func TestEveryChangingToolLeavesARecordAndNoLookingOne(t *testing.T) {
	b := deafMail(t)

	for _, name := range []string{"list_drives", "list_background", "machine_status", "machine_needs", "voice_status", "check_claims",
		"compare_versions", "places_it_learns_from", "brain_copies", "translate", "read_email", "what_is_on", "list_todos"} {
		tool, _ := b.Agent.Registry.Get(name)
		if d, lasting := tools.DeedOf(name, tool, json.RawMessage(`{}`), "en"); lasting {
			t.Errorf("%s: %+v", name, d)
		}
	}

	looksAtTimes := map[string]bool{"places_it_learns_from": true, "game_check": true, "films_without_subtitles": true}

	for _, tool := range b.Agent.Registry.Callable() {
		d, lasting := tools.DeedOf(tool.Name(), tool, json.RawMessage(`{"path":"/home/alex/a.txt","title":"Lunch"}`), "bg")
		if tool.Risk() == tools.Mutating && !looksAtTimes[tool.Name()] && (!lasting || d.Kind == "" || strings.Contains(d.What, "\n")) {
			t.Errorf("%s: %+v %v", tool.Name(), d, lasting)
		}
	}
}
