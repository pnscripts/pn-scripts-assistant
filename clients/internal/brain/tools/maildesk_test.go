package tools

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/store"
)

func deskFor(t *testing.T) (MailDesk, *store.DB) {
	t.Helper()

	db, err := store.Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	return MailDesk{
		Account: func() mail.Account { return mail.Account{} },
		Local:   ReadMailbox{Home: fakeThunderbird(t)},
		Drafts:  db,
	}, db
}

func TestTheDigestSortsThunderbirdsInbox(t *testing.T) {
	desk, _ := deskFor(t)

	out, err := call(t, MailDigest{Desk: desk}, map[string]any{"hours": 24 * 3650})
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"From Thunderbird on this computer: 2 messages", "From people (1)",
		"[local:ImapMail/imap.example.com/INBOX:3] Plugin Review: Проверка of your plugin",
		"Newsletters and notifications (1): Grid Operator"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}

	if strings.Contains(out, "deleted one") {
		t.Error("a deleted message was listed")
	}
}

/*
 * A reply drafted to a message takes its address and subject from it, sends
 * nothing, and waits; sending it needs the owner's yes every time and shows
 * the whole message.
 */
func TestAReplyIsDraftedAndWaitsForAYes(t *testing.T) {
	desk, db := deskFor(t)

	out, err := call(t, DraftReply{Desk: desk}, map[string]any{
		"answers": "local:ImapMail/imap.example.com/INBOX:3", "body": "Благодаря, ще прегледам.",
	})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "Nothing has been sent") {
		t.Errorf("%s", out)
	}

	waiting, _ := db.Drafts(store.DraftWaiting, 0)
	if len(waiting) != 1 || waiting[0].To != "reviews@example.org" || waiting[0].Subject != "Re: Проверка of your plugin" ||
		!strings.Contains(waiting[0].Answers, "Plugin Review") {
		t.Fatalf("%+v", waiting)
	}

	send := SendDraft{Desk: desk}
	raw, _ := json.Marshal(map[string]any{"id": waiting[0].ID})

	if send.Risk() != Mutating || !strings.Contains(ConsentFor(send, raw), "in your name") {
		t.Error("sending a draft does not ask every time")
	}

	if summary := send.Summarize(raw); !strings.Contains(summary, "Send to reviews@example.org") ||
		!strings.Contains(summary, "Благодаря, ще прегледам.") {
		t.Errorf("the approval does not show the message: %s", summary)
	}

	if _, err := send.Execute(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "Settings") {
		t.Errorf("sending with no account: %v", err)
	}

	if still, _ := db.Draft(waiting[0].ID); still.Status != store.DraftWaiting {
		t.Errorf("a draft that could not be sent is %s", still.Status)
	}

	if _, err := call(t, DraftReply{Desk: desk}, map[string]any{"body": "Hi"}); err == nil {
		t.Error("a draft to nobody was kept")
	}

	if _, err := call(t, DraftReply{Desk: desk}, map[string]any{"answers": "local:nowhere:9", "body": "Hi"}); err == nil {
		t.Error("a reply to a message that is not there was kept")
	}
}

func TestWithNoMailboxTheDigestSaysSo(t *testing.T) {
	desk := MailDesk{Account: func() mail.Account { return mail.Account{} }, Local: ReadMailbox{Home: t.TempDir()}}

	if _, err := call(t, MailDigest{Desk: desk}, map[string]any{}); err != ErrNoMail {
		t.Errorf("%v", err)
	}
}

/*
 * The yes sends the words the question showed, or nothing.
 *
 * Found by the 1.0 security review: the approval stored only the draft's
 * number, so a draft edited between the question and the yes went out with
 * words the owner never saw. The pinned fingerprint now travels with it.
 */
func TestADraftChangedAfterTheQuestionIsNotSent(t *testing.T) {
	desk, db := deskFor(t)

	dr, err := db.AddDraft("anna@example.org", "Hello", "The words you saw.", "", "")
	if err != nil {
		t.Fatal(err)
	}

	send := SendDraft{Desk: desk}
	raw, _ := json.Marshal(map[string]any{"id": dr.ID})

	pinned := send.Pin(raw)
	if !strings.Contains(string(pinned), `"seen"`) {
		t.Fatalf("nothing was pinned: %s", pinned)
	}

	if _, err := db.ChangeDraft(dr.ID, "anna@example.org", "Hello", "Other words."); err != nil {
		t.Fatal(err)
	}

	if _, err := send.Execute(context.Background(), pinned); !errors.Is(err, errDraftChanged) {
		t.Errorf("a changed draft: %v", err)
	}

	// Asked again, the new words are what is pinned, and it goes on to the
	// next check (here: no mail account).
	if _, err := send.Execute(context.Background(), send.Pin(raw)); err == nil || errors.Is(err, errDraftChanged) ||
		!strings.Contains(err.Error(), "Settings") {
		t.Errorf("an unchanged draft: %v", err)
	}
}

/*
 * For somebody else's approval (an office, 2.0.0) a mail is said in two
 * parts: where it goes, its subject and what is attached, and then its
 * text. The first part is what a cut line never loses.
 */
func TestADraftForAnApproverSaysWhereItGoesBeforeItsText(t *testing.T) {
	desk, db := deskFor(t)

	body := strings.Repeat("A long paragraph of the offer. ", 200)

	dr, err := db.AddDraft("anna@example.org", "Our offer", body, "", "")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.AddDraftFile(dr.ID, "prices.pdf", "application/pdf", []byte("%PDF")); err != nil {
		t.Fatal(err)
	}

	raw, _ := json.Marshal(map[string]any{"id": dr.ID})

	head, text := ForApprover(SendDraft{Desk: desk}, raw)
	if head != "To: anna@example.org. Subject: Our offer. Attached: prices.pdf" || text != strings.TrimSpace(body) && text != body {
		t.Errorf("the draft for an approver: %q, then %.40q", head, text)
	}

	// A draft that is not there says so, and shows no text as if it were one.
	gone, _ := json.Marshal(map[string]any{"id": dr.ID + 100})

	if head, text := ForApprover(SendDraft{Desk: desk}, gone); !strings.Contains(head, "could not be read") || text != "" {
		t.Errorf("a draft that is not there: %q, %q", head, text)
	}

	mail, _ := json.Marshal(map[string]string{"to": "b@example.org", "subject": "Hi", "body": "The text."})

	if head, text := ForApprover(SendEmail{}, mail); head != "To: b@example.org. Subject: Hi" || text != "The text." {
		t.Errorf("a mail for an approver: %q, %q", head, text)
	}

	// A tool that says nothing of its own: no head, and its summary.
	if head, text := ForApprover(ReadFile{}, json.RawMessage(`{"path":"/tmp/x"}`)); head != "" || text != (ReadFile{}).Summarize(json.RawMessage(`{"path":"/tmp/x"}`)) {
		t.Errorf("an ordinary tool: %q, %q", head, text)
	}
}

// Once nobody confirmed a sending, a later try that surely did not go changes
// nothing about it (review pass 4): whatever stops it, both are told.
func TestAnUnconfirmedDraftStaysSo(t *testing.T) {
	desk, db := deskFor(t)
	desk.Account = func() mail.Account {
		return mail.Account{Host: "127.0.0.1", SMTPHost: "127.0.0.1", SMTPPort: 1, User: "alex", Password: "x", From: "alex@juniperprints.example"}
	}

	d, err := db.AddDraft("mira@oakandquill.example", "Posters", "They are ready.", "", "")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := SendWaitingDraft(desk, d.ID); err == nil || strings.Contains(err.Error(), notdone.EarlierUnsure) {
		t.Errorf("the first try: %v", err)
	}

	if now, _ := db.Draft(d.ID); now.Status != store.DraftFailed {
		t.Fatalf("%+v", now)
	}

	_, _ = db.ClaimDraft(d.ID)
	_ = db.UnconfirmedDraft(d.ID, "no answer")

	for range 2 {
		if _, err := SendWaitingDraft(desk, d.ID); err == nil || !strings.HasSuffix(err.Error(), notdone.EarlierUnsure) {
			t.Errorf("a later try: %v", err)
		}

		now, _ := db.Draft(d.ID)
		if first, last, both := strings.Cut(now.Note, "\n"); now.Status != store.DraftUnconfirmed || !both || first != "no answer" || strings.Contains(last, "\n") {
			t.Errorf("%+v", now)
		}
	}

	// A placeholder in the text stops it as well, and it stays unconfirmed.
	if _, err := db.ChangeDraft(d.ID, d.To, d.Subject, "Dear [Name], they are ready."); err != nil {
		t.Fatal(err)
	}

	if _, err := SendWaitingDraft(desk, d.ID); err == nil {
		t.Error("a placeholder was sent")
	}

	if now, _ := db.Draft(d.ID); now.Status != store.DraftUnconfirmed {
		t.Errorf("%+v", now)
	}
}
