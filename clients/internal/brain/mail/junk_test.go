package mail

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/mail/fakemail"
)

// standIn is a fake mail server on loopback, trusted by the account it
// returns alone. Nothing reaches a real server.
func standIn(t *testing.T) (*fakemail.Server, Account) {
	t.Helper()

	s, err := fakemail.Start()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(s.Close)

	return s, Account{Host: "127.0.0.1", Port: fakemail.Port(s.IMAPAddr), User: "me@example.com", Password: "x",
		SMTPHost: "127.0.0.1", SMTPPort: fakemail.Port(s.SMTPAddr), Roots: s.Roots}
}

func bySubject(subject string) func(Message) bool {
	return func(m Message) bool { return m.Subject == subject }
}

func threeMessages(s *fakemail.Server) {
	s.AddFolder("Junk", `\Junk`)
	s.AddFolder("Archive", "")
	s.Add("INBOX", map[string]string{"From": "Anna <anna@example.com>", "Subject": "Offer", "Message-ID": "<a1@example.com>"}, "Hello\r\n")
	s.Add("INBOX", map[string]string{"From": "\"Bank\" <x@bank-secure.example>", "Subject": "Confirm your account",
		"Message-ID": "<b2@example.com>", "Received": "from evil.example"}, "Click\r\n")
	s.Add("INBOX", map[string]string{"From": "Bob <bob@example.com>", "Subject": "Lunch"}, "Hi\r\n")
}

func TestASuspiciousMessageIsMovedToTheJunkFolder(t *testing.T) {
	s, a := standIn(t)
	threeMessages(s)

	folder, _, err := MoveToJunk(a, "INBOX", 2, bySubject("Confirm your account"))
	if err != nil || folder != "Junk" {
		t.Fatalf("moved to %q: %v", folder, err)
	}

	if got := strings.Join(s.Folder("INBOX"), ","); got != "Offer,Lunch" {
		t.Errorf("inbox now %s", got)
	}

	if got := strings.Join(s.Folder("Junk"), ","); got != "Confirm your account" {
		t.Errorf("junk now %s", got)
	}

	// Moved by its UID, not by the number that moves.
	moved := false

	for _, c := range s.Commands() {
		if strings.HasPrefix(c, "UID MOVE ") {
			moved = true
		}
	}

	if !moved {
		t.Errorf("no UID MOVE: %v", s.Commands())
	}
}

// The number now names another message: nothing is moved.
func TestAMessageThatMovedIsNotTakenForAnother(t *testing.T) {
	s, a := standIn(t)
	threeMessages(s)

	if _, _, err := MoveToJunk(a, "INBOX", 3, bySubject("Confirm your account")); !errors.Is(err, ErrNotThatMessage) {
		t.Fatalf("want ErrNotThatMessage, got %v", err)
	}

	if len(s.Folder("Junk")) != 0 || len(s.Folder("INBOX")) != 3 {
		t.Errorf("something moved: %v %v", s.Folder("INBOX"), s.Folder("Junk"))
	}

	if _, _, err := MoveToJunk(a, "INBOX", 9, nil); !errors.Is(err, ErrNotThatMessage) {
		t.Errorf("a number past the end: %v", err)
	}
}

func TestWithoutMoveOnlyThatMessageIsExpunged(t *testing.T) {
	s, a := standIn(t)
	s.Move = false
	threeMessages(s)

	if _, _, err := MoveToJunk(a, "INBOX", 2, bySubject("Confirm your account")); err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(s.Folder("INBOX"), ","); got != "Offer,Lunch" {
		t.Errorf("inbox now %s", got)
	}

	for _, c := range s.Commands() {
		if c == "EXPUNGE" {
			t.Errorf("a whole-folder EXPUNGE was sent: %v", s.Commands())
		}
	}
}

func TestAServerThatCannotMoveOneMessageIsRefused(t *testing.T) {
	s, a := standIn(t)
	s.Move, s.UIDPlus = false, false
	threeMessages(s)

	if _, _, err := MoveToJunk(a, "INBOX", 2, nil); !errors.Is(err, ErrCannotMove) {
		t.Fatalf("want ErrCannotMove, got %v", err)
	}

	if len(s.Folder("INBOX")) != 3 {
		t.Error("something moved")
	}
}

func TestTheJunkFolderIsFoundByMarkOrName(t *testing.T) {
	s, a := standIn(t)
	s.AddFolder("Archive", "")
	s.Add("INBOX", map[string]string{"From": "x@example.com", "Subject": "Win"}, "")

	if _, _, err := MoveToJunk(a, "INBOX", 1, nil); !errors.Is(err, ErrNoJunkFolder) {
		t.Fatalf("no junk folder: %v", err)
	}

	s.AddFolder("INBOX.Spam", "")

	if folder, _, err := MoveToJunk(a, "INBOX", 1, nil); err != nil || folder != "INBOX.Spam" {
		t.Fatalf("by name: %q %v", folder, err)
	}

	got := junkFolder([]string{
		`* LIST (\HasNoChildren) "/" "Spam"`,
		`* LIST (\HasNoChildren \Junk) "/" "[Gmail]/Нежелана"`,
	}, "INBOX")
	if got != "[Gmail]/Нежелана" {
		t.Errorf("the \\Junk mark did not win: %q", got)
	}

	if got := junkFolder([]string{`* LIST (\Junk) "/" "INBOX"`}, "INBOX"); got != "" {
		t.Errorf("the folder itself was picked: %q", got)
	}
}

func TestEveryHeaderIsShownAndNothingIsMarkedRead(t *testing.T) {
	s, a := standIn(t)
	threeMessages(s)

	msg, raw, err := Headers(a, "INBOX", 2, bySubject("Confirm your account"))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(raw, "Received: from evil.example") || msg.MessageID != "<b2@example.com>" {
		t.Errorf("headers %q, message %+v", raw, msg)
	}

	if _, _, err := Headers(a, "INBOX", 1, bySubject("Confirm your account")); !errors.Is(err, ErrNotThatMessage) {
		t.Errorf("another message was shown: %v", err)
	}

	for _, c := range s.Commands() {
		if strings.HasPrefix(c, "SELECT") || strings.Contains(c, "STORE") {
			t.Errorf("reading the headers could change the folder: %q", c)
		}
	}
}

func TestTheMessageIDIsRead(t *testing.T) {
	s, a := standIn(t)
	threeMessages(s)

	list, err := Recent(a, "INBOX", 10)
	if err != nil {
		t.Fatal(err)
	}

	if len(list) != 3 || list[1].MessageID != "<b2@example.com>" || list[2].MessageID != "<a1@example.com>" {
		t.Errorf("%+v", list)
	}
}

// A message with files goes as multipart/mixed: the text, then each file by
// its name in any alphabet, in base64.
func TestFilesGoWithTheMessage(t *testing.T) {
	s, a := standIn(t)

	said, err := SendWith(a, []string{"you@example.com"}, "Поръчка", "Здравейте,\nприкачвам потвърждението.",
		[]Attachment{{Name: "потвърждение.pdf", Type: "application/pdf", Data: []byte("%PDF-1.4 fake")}})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(said, "потвърждение.pdf") {
		t.Errorf("said %q", said)
	}

	sent := s.Sent()
	if len(sent) != 1 {
		t.Fatalf("%d sent", len(sent))
	}

	msg, err := mail.ReadMessage(strings.NewReader(sent[0]))
	if err != nil {
		t.Fatal(err)
	}

	kind, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/mixed" {
		t.Fatalf("%q %v", kind, err)
	}

	parts := multipart.NewReader(msg.Body, params["boundary"])

	text, err := parts.NextPart()
	if err != nil {
		t.Fatal(err)
	}

	words, _ := io.ReadAll(text)
	if !strings.Contains(string(words), "прикачвам потвърждението") {
		t.Errorf("text %q", words)
	}

	file, err := parts.NextPart()
	if err != nil {
		t.Fatal(err)
	}

	if file.FileName() != "потвърждение.pdf" {
		t.Errorf("file name %q", file.FileName())
	}

	data, _ := io.ReadAll(file) // multipart decodes quoted-printable only; base64 by hand
	if !strings.Contains(string(data), "JVBERi0xLjQgZmFrZQ") {
		t.Errorf("file data %q", data)
	}

	if _, err := parts.NextPart(); err != io.EOF {
		t.Errorf("more parts: %v", err)
	}
}

func TestTooMuchToAttachIsRefusedBeforeConnecting(t *testing.T) {
	s, a := standIn(t)

	_, err := SendWith(a, []string{"you@example.com"}, "Big", "x",
		[]Attachment{{Name: "a.bin", Data: make([]byte, MostAttached+1)}})
	if err == nil || len(s.Sent()) != 0 {
		t.Fatalf("sent anyway: %v", err)
	}
}

// A file name cannot add a header line.
func TestAFileNameCannotAddAHeader(t *testing.T) {
	m := composeWith("me@example.com", []string{"you@example.com"}, "Hi", "x",
		[]Attachment{{Name: "a.pdf\r\nBcc: evil@example.com", Type: "text/plain\r\nX: y", Data: []byte("1")}})

	if strings.Contains(m, "\r\nBcc:") || strings.Contains(m, "\r\nX: y") {
		t.Errorf("a header got in:\n%s", m)
	}
}

/*
 * A reply for message 2 may come after an unsolicited FETCH of message 1,
 * and the UID may follow the header literal (RFC 3501 allows both). The
 * UID moved is message 2's, never the first one seen (review of step 5).
 */
func TestTheUIDMovedIsTheMessagesOwn(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "stray first", true: "stray after"}[after], func(t *testing.T) { uidOwn(t, after) })
	}
}

func uidOwn(t *testing.T, after bool) {
	s, a := standIn(t)
	s.Awkward, s.AwkwardAfter = !after, after
	threeMessages(s)

	if _, _, err := MoveToJunk(a, "INBOX", 2, bySubject("Confirm your account")); err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(s.Folder("INBOX"), ","); got != "Offer,Lunch" {
		t.Errorf("inbox now %s", got)
	}

	if got := strings.Join(s.Folder("Junk"), ","); got != "Confirm your account" {
		t.Errorf("junk now %s", got)
	}
}

// Files of a kind that may not travel in base64 go as plain bytes.
func TestAMessageOrMultipartFileGoesAsBytes(t *testing.T) {
	m := composeWith("me@example.com", []string{"you@example.com"}, "Hi", "x",
		[]Attachment{{Name: "old.eml", Type: "message/rfc822", Data: []byte("From: a")}, {Name: "b.mix", Type: "multipart/mixed", Data: []byte("x")}})

	if strings.Contains(m, "Content-Type: message/") || strings.Contains(m, "Content-Type: multipart/mixed; name") {
		t.Errorf("a message or multipart part in base64:\n%s", m)
	}
}
