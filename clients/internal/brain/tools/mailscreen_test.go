package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/mail/fakemail"
	"pn-scripts-assistant/internal/brain/maildesk"
	"pn-scripts-assistant/internal/brain/store"
)

// A desk on a stand-in mail server on loopback; nothing reaches a real one.
func deskOnStandIn(t *testing.T) (MailDesk, *fakemail.Server) {
	t.Helper()

	desk, _ := deskFor(t)

	s, err := fakemail.Start()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(s.Close)

	s.AddFolder("Junk", `\Junk`)
	s.Add("INBOX", map[string]string{"From": "Office Supply <office@supply.example>", "Subject": "Invoice for December",
		"Date": "Mon, 7 Dec 2026 09:12:00 +0200", "Message-ID": "<inv-12@supply.example>"}, "Please confirm.\r\n")
	s.Add("INBOX", map[string]string{"From": "\"Bank\" <verify@bank-secure.example>", "Subject": "Confirm your account today",
		"Date": "Sun, 6 Dec 2026 22:41:00 +0200", "Received": "from unknown.example"}, "Click here\r\n")

	account := mail.Account{Host: "127.0.0.1", Port: fakemail.Port(s.IMAPAddr), User: "me@example.com", Password: "x",
		SMTPHost: "127.0.0.1", SMTPPort: fakemail.Port(s.SMTPAddr), Roots: s.Roots}
	desk.Account = func() mail.Account { return account }

	return desk, s
}

func itemNamed(t *testing.T, d maildesk.Digest, subject string) maildesk.Item {
	t.Helper()

	for _, group := range [][]maildesk.Item{d.Suspicious, d.Reply, d.People, d.Bulk} {
		for _, it := range group {
			if it.Subject == subject {
				return it
			}
		}
	}

	t.Fatalf("%q is not in the digest: %+v", subject, d)

	return maildesk.Item{}
}

// A reply drafted to a message carries that message's key, so the list can
// say "draft ready" beside it; the key comes from the Message-ID.
func TestADraftIsKnownByTheMessageItAnswers(t *testing.T) {
	desk, _ := deskOnStandIn(t)

	d, _, err := desk.Digest(context.Background(), 24*3650)
	if err != nil {
		t.Fatal(err)
	}

	invoice := itemNamed(t, d, "Invoice for December")
	if invoice.Key != maildesk.Key("", "", "", "<inv-12@supply.example>") {
		t.Fatalf("key %q", invoice.Key)
	}

	dr, _, err := desk.Keep(context.Background(), invoice.Ref, "", "", "Thank you, we pay by 10.12.")
	if err != nil {
		t.Fatal(err)
	}

	if dr.AnswersKey != invoice.Key || dr.Subject != "Re: Invoice for December" {
		t.Errorf("%+v", dr)
	}
}

func TestAMessageMovesToSpamOnlyWhileItIsTheOneShown(t *testing.T) {
	desk, s := deskOnStandIn(t)

	d, _, _ := desk.Digest(context.Background(), 24*3650)
	bank := itemNamed(t, d, "Confirm your account today")
	invoice := itemNamed(t, d, "Invoice for December")

	// The invoice's key with the bank message's number: refused.
	if _, err := desk.MoveToJunk(context.Background(), bank.Ref, invoice.Key); !errors.Is(err, ErrMailMoved) {
		t.Fatalf("want ErrMailMoved, got %v", err)
	}

	raw, err := desk.Headers(context.Background(), bank.Ref, bank.Key)
	if err != nil || !strings.Contains(raw, "Received: from unknown.example") {
		t.Fatalf("headers %q %v", raw, err)
	}

	moved, err := desk.MoveToJunk(context.Background(), bank.Ref, bank.Key)
	if err != nil || moved.Folder != "Junk" || moved.Subject != "Confirm your account today" || !strings.Contains(moved.From, "bank-secure.example") {
		t.Fatalf("%+v %v", moved, err)
	}

	if got := s.Folder("Junk"); len(got) != 1 || got[0] != "Confirm your account today" {
		t.Errorf("junk %v", got)
	}

	// The same press again: the number now names nothing.
	if _, err := desk.MoveToJunk(context.Background(), bank.Ref, bank.Key); !errors.Is(err, ErrMailMoved) {
		t.Errorf("again: %v", err)
	}
}

func TestThunderbirdsMailIsShownButNotMoved(t *testing.T) {
	desk, _ := deskFor(t)

	d, source, err := desk.Digest(context.Background(), 24*3650)
	if err != nil || source != SourceThunderbird {
		t.Fatal(source, err)
	}

	it := itemNamed(t, d, "Planned interruption")

	raw, err := desk.Headers(context.Background(), it.Ref, it.Key)
	if err != nil || !strings.HasPrefix(raw, "X-Mozilla-Status: 0001\nFrom: Grid Operator") || strings.Contains(raw, "Power will be off") {
		t.Fatalf("%q %v", raw, err)
	}

	if _, err := desk.Headers(context.Background(), it.Ref, "another"); !errors.Is(err, ErrMailMoved) {
		t.Errorf("another key: %v", err)
	}

	if _, err := desk.MoveToJunk(context.Background(), it.Ref, it.Key); !errors.Is(err, ErrLocalReadOnly) {
		t.Errorf("a Thunderbird message was moved: %v", err)
	}
}

// Send takes the files that are on the draft when it is pressed, and the
// question a model put up holds its files: one added after it is a change.
func TestFilesGoWithTheDraftAndAreHeldByTheQuestion(t *testing.T) {
	desk, s := deskOnStandIn(t)
	db := desk.Drafts.(*store.DB)

	dr, err := db.AddDraft("office@supply.example", "Re: Invoice", "Attached is the confirmation.", "", "")
	if err != nil {
		t.Fatal(err)
	}

	send := SendDraft{Desk: desk}
	raw, _ := json.Marshal(map[string]any{"id": dr.ID})
	pinned := send.Pin(raw)

	if _, err := db.AddDraftFile(dr.ID, "confirmation.pdf", "application/pdf", []byte("%PDF-1.4 x")); err != nil {
		t.Fatal(err)
	}

	if _, err := send.Execute(context.Background(), pinned); !errors.Is(err, errDraftChanged) {
		t.Fatalf("a file added after the question: %v", err)
	}

	if len(s.Sent()) != 0 {
		t.Fatal("sent anyway")
	}

	// Asked again, the question shows the file and the yes sends it.
	if sum := send.SummarizeIn(raw, "bg"); !strings.Contains(sum, "Прикачени: confirmation.pdf") {
		t.Errorf("the question does not show the file: %q", sum)
	}

	if _, err := send.Execute(context.Background(), send.Pin(raw)); err != nil {
		t.Fatal(err)
	}

	sent := s.Sent()
	if len(sent) != 1 || !strings.Contains(sent[0], "filename=confirmation.pdf") || !strings.Contains(sent[0], "multipart/mixed") {
		t.Fatalf("%v", sent)
	}

	// Sent: the files are let go, and the record names them.
	if left, _ := db.DraftFiles(dr.ID, false); len(left) != 0 {
		t.Errorf("files kept: %+v", left)
	}

	if got, _ := db.Draft(dr.ID); !strings.Contains(got.Note, "attached: confirmation.pdf") {
		t.Errorf("note %q", got.Note)
	}
}

// The Mail page's Send (its owner's press) sends the draft with its files.
func TestThePagesSendCarriesTheFiles(t *testing.T) {
	desk, s := deskOnStandIn(t)
	db := desk.Drafts.(*store.DB)

	dr, _ := db.AddDraft("office@supply.example", "Re: Invoice", "Здравейте,\nприкачвам потвърждението.", "", "")
	if _, err := db.AddDraftFile(dr.ID, "потвърждение.pdf", "application/pdf", []byte("%PDF x")); err != nil {
		t.Fatal(err)
	}

	if _, err := SendWaitingDraft(desk, dr.ID); err != nil {
		t.Fatal(err)
	}

	if sent := s.Sent(); len(sent) != 1 || !strings.Contains(sent[0], "filename*=utf-8''") {
		t.Errorf("%v", sent)
	}
}
