package tools

import (
	"pn-scripts-assistant/internal/brain/scam"

	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/polish"
)

/*
 * The owner's mail.
 *
 * Registered only when a mailbox has been set up, like the smart-home tools:
 * a tool the model can see is a tool it will try, and an assistant that keeps
 * offering to read mail it cannot reach is worse than one that does not offer.
 *
 * Reading is Safe and sending is Mutating, which is the same line drawn
 * everywhere else here. Reading looks at something that already exists.
 * Sending puts words in its owner's name in front of another person, and it
 * cannot be taken back — that is the clearest case for the queue there is.
 */

// ReadEmail lists recent messages.
type ReadEmail struct {
	Account func() mail.Account

	// Lookup is as in ReadMailbox: the scam check's question to the
	// network, or nil.
	Lookup func() scam.Lookup
}

func (ReadEmail) Name() string { return "read_email" }

func (ReadEmail) Description() string {
	return "List the most recent emails in the owner's mailbox, newest first, " +
		"with who they are from and what they are about. Give a number to read " +
		"one of them in full."
}

func (ReadEmail) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"count": {"type": "integer", "description": "How many to list, default 10"},
			"number": {"type": "integer", "description": "Read this one in full, from a previous listing"},
			"folder": {"type": "string", "description": "Which mailbox, default INBOX"}
		}
	}`)
}

func (ReadEmail) Risk() Risk { return Safe }

func (x ReadEmail) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (ReadEmail) SummarizeIn(raw json.RawMessage, lang string) string {
	var a emailArgs

	_ = json.Unmarshal(raw, &a)

	if a.Number > 0 {
		return fmt.Sprintf(Say(lang, "Read email %d", "Прочитане на имейл %d"), a.Number)
	}

	return Say(lang, "List your recent email", "Списък на последните ви имейли")
}

type emailArgs struct {
	Count  int    `json:"count"`
	Number int    `json:"number"`
	Folder string `json:"folder"`
}

// imapRef is a message's reference, as the digest writes it.
func imapRef(folder string, number int) string {
	if folder == "" {
		folder = "INBOX"
	}

	return fmt.Sprintf("imap:%s:%d", folder, number)
}

func (t ReadEmail) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	if t.Account == nil {
		return "", fmt.Errorf("no mailbox is set up")
	}

	var a emailArgs

	if err := someArgsOf(raw, &a); err != nil {
		return "", err
	}

	account := t.Account()

	if a.Number > 0 {
		msg, err := mail.Read(account, a.Folder, a.Number)
		if err != nil {
			return "", err
		}

		saw(ctx, imapRef(a.Folder, a.Number), accountName(account), keyOf(msg))

		body := msg.Body
		if len(body) > MaxReadBytes {
			body = body[:MaxReadBytes] + "\n\n[truncated]"
		}

		var look scam.Lookup
		if t.Lookup != nil {
			look = t.Lookup()
		}

		verdict := scam.Check(scam.Message{From: msg.From, ReplyTo: msg.ReplyTo, Subject: msg.Subject, Body: msg.Body}, look)

		return fmt.Sprintf("From: %s\nDate: %s\nSubject: %s\nReference: %s\n\n%s\n\n%s",
			msg.From, msg.Date, msg.Subject, imapRef(a.Folder, a.Number), body, verdict), nil
	}

	count := a.Count
	if count <= 0 || count > 50 {
		count = 10
	}

	messages, err := mail.Recent(account, a.Folder, count)
	if err != nil {
		return "", err
	}

	if len(messages) == 0 {
		return "There is nothing in the mailbox.", nil
	}

	var b strings.Builder

	for _, m := range messages {
		saw(ctx, imapRef(a.Folder, m.Number), accountName(account), keyOf(m))

		fmt.Fprintf(&b, "%d. %s: %s (%s)", m.Number, m.From, m.Subject, m.Date)

		if v := scam.Check(scam.Message{From: m.From, ReplyTo: m.ReplyTo, Subject: m.Subject}, nil); v.Warns() {
			b.WriteString(" [scam check: " + v.Level + "]")
		}

		b.WriteString(" [" + imapRef(a.Folder, m.Number) + "]\n")
	}

	return strings.TrimRight(b.String(), "\n"), nil
}

// SendEmail sends one. Owner is as in MailDesk.
type SendEmail struct {
	Account func() mail.Account
	Owner   func() string
}

func (SendEmail) Name() string { return "send_email" }

func (SendEmail) Description() string {
	return "Send an email from the owner's address. Always says who it is to, " +
		"what the subject is and what it says, and waits for the owner to agree."
}

func (SendEmail) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"to": {"type": "string", "description": "Who it is for; several separated by commas"},
			"subject": {"type": "string", "description": "The subject line"},
			"body": {"type": "string", "description": "What the message says"}
		},
		"required": ["to", "subject", "body"]
	}`)
}

// Mutating, and of everything here this is the one that most deserves it:
// a sent message is in front of another person and cannot be recalled.
func (SendEmail) Risk() Risk { return Mutating }

/*
 * Summarize shows the whole message, not a description of it.
 *
 * The person approving this is agreeing to words going out in their name. A
 * summary that says "send an email to Anna" hides the only part that matters,
 * and an approval given to a summary like that is worth nothing.
 */
func (x SendEmail) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (SendEmail) SummarizeIn(raw json.RawMessage, lang string) string {
	var a sendArgs

	_ = json.Unmarshal(raw, &a)

	return fmt.Sprintf(Say(lang, "Send to %s\nSubject: %s\n\n%s", "Изпращане до %s\nТема: %s\n\n%s"), a.To, a.Subject, a.Body)
}

// ForApprover is the mail for somebody else's approval: where it goes
// and its subject first, then its text.
func (SendEmail) ForApprover(raw json.RawMessage) (string, string) {
	var a sendArgs

	_ = json.Unmarshal(raw, &a)

	return "To: " + a.To + ". Subject: " + a.Subject, a.Body
}

type sendArgs struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

func (t SendEmail) Execute(_ context.Context, raw json.RawMessage) (string, error) {
	if t.Account == nil {
		return "", fmt.Errorf("no mailbox is set up")
	}

	var a sendArgs

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	var to []string

	for _, address := range strings.Split(a.To, ",") {
		if address = strings.TrimSpace(address); address != "" {
			to = append(to, address)
		}
	}

	// A placeholder left in ("[Name]") never reaches a reader.
	if r := polish.Polish(polish.Draft{Text: a.Body}, time.Now()); r.Blocking {
		return "", fmt.Errorf("not sent: %s", blockingWords(r))
	}

	said, err := mail.Send(t.Account(), to, a.Subject, a.Body)
	if err != nil {
		return "", err
	}

	// Shown again as it went: to whom, from where, when, and the words.
	return SentAs(said, t.Account().From, to, a.Subject, a.Body, time.Now()), nil
}
