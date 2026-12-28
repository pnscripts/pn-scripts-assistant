package tools

import (
	"context"
	"encoding/json"
	"errors"
	netmail "net/mail"
	"regexp"
	"strings"

	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/maildesk"
)

/*
 * Which message a draft answers, when the model says that it answers one.
 *
 * The reference comes from the mail tools, and a small model fills the field
 * in whether or not there was a message: asked for a NEW mail, it gave the
 * example out of the tool's own description, the program went to the
 * incoming mailbox for it, and the draft was lost with the connection. So a
 * reference is believed only when the program itself fetched or listed that
 * message in this conversation (SeenMail). One it has not
 * seen never stops a draft that says who it is for; and where the
 * person asked for a reply, the draft says that it is tied to no message.
 */

/*
 * SeenMail is one message the program itself fetched or listed in a
 * conversation: where it is (its reference: server or this computer, folder,
 * number), in which account, and which message it was. A number moves when a
 * message before it goes, and another mailbox has the same numbers, so none
 * of the three is enough alone.
 */
type SeenMail struct {
	Ref     string
	Account string
	Key     string // maildesk.Key
}

// Shown is the mail a conversation has seen. Saw keeps what a mail tool just
// fetched or listed; Seen finds it again. Either may be nil.
type Shown struct {
	Saw  func(SeenMail)
	Seen func(ref, account string) (SeenMail, bool)
}

type shownKey struct{}

// WithShown hands a call the mail its conversation has seen.
func WithShown(ctx context.Context, s Shown) context.Context {
	return context.WithValue(ctx, shownKey{}, s)
}

func shownIn(ctx context.Context) (Shown, bool) {
	s, ok := ctx.Value(shownKey{}).(Shown)

	return s, ok
}

// saw keeps a message that was really fetched or listed.
func saw(ctx context.Context, ref, account, key string) {
	if s, ok := shownIn(ctx); ok && s.Saw != nil {
		s.Saw(SeenMail{Ref: tidyRef(ref), Account: account, Key: key})
	}
}

// accountName tells one mailbox from another without saying which it is.
func accountName(a mail.Account) string {
	return maildesk.Key(strings.ToLower(a.User), strings.ToLower(a.Host), "", "")
}

// onThisComputer is the account of mail read from Thunderbird's folders.
const onThisComputer = "local"

func (m MailDesk) accountOf(ref string) string {
	if strings.HasPrefix(ref, "imap:") && m.Account != nil {
		return accountName(m.Account())
	}

	return onThisComputer
}

// tidyRef is a reference as it is compared: INBOX is one folder however it
// is written, and any other name is taken as it stands.
func tidyRef(ref string) string {
	ref = strings.Trim(strings.TrimSpace(ref), "[]`\"' ")

	if kind, box, number, err := splitRef(ref); err == nil && kind == "imap" && strings.EqualFold(box, "INBOX") {
		return imapRef("INBOX", number)
	}

	return ref
}

/*
 * seen is the message a reference named when this conversation saw it. A
 * call that comes with no word of what was seen (the Mail page, a test of
 * the tool alone) is believed, with nothing to check it by.
 */
func (m MailDesk) seen(ctx context.Context, ref string) (SeenMail, bool) {
	s, told := shownIn(ctx)
	if !told {
		return SeenMail{Ref: ref}, true
	}

	if s.Seen == nil {
		return SeenMail{}, false
	}

	return s.Seen(ref, m.accountOf(ref))
}

var replyWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:reply|replying|respond|response|answer|write back|отговор|отговори|отговорете|отговориш|отвърни|отвърнете|върни отговор)(?:[^\p{L}]|$)`)

// asksForReply reports a person who asked for a reply, not for a new message.
func asksForReply(words string) bool { return replyWords.MatchString(words) }

// ErrNotRead is a reply to a message nobody has read here.
var ErrNotRead = errors.New("the message it answers was not read in this conversation: read the mail first and give the reference " +
	"shown with that message; for a new message leave answers out and say in to who it is for")

// ErrMovedOn is a reference that now names another message.
var ErrMovedOn = errors.New("another message has that number now: read the mail again and give the reference shown with the message")

/*
 * meantReply is the message a draft answers, or none, and what must be said with
 * the draft when the person asked for a reply and there is none.
 */
func (m MailDesk) meantReply(ctx context.Context, answers, to string) (ref, warning string, err error) {
	ref = tidyRef(answers)

	if ref == "" {
		return "", "", nil
	}

	if _, ok := m.seen(ctx, ref); ok {
		return ref, "", nil
	}

	switch {
	case strings.TrimSpace(to) == "":
		return "", "", ErrNotRead
	case asksForReply(WordsOf(ctx)):
		lang := "en"
		if SaysBulgarian(WordsOf(ctx)) {
			lang = "bg"
		}

		return "", Say(lang, "it was not found here, so this draft is not tied to any message. Check who it goes to.",
			"то не беше намерено тук и черновата не е свързана с никое писмо. Проверете до кого отива."), nil
	}

	return "", "", nil
}

// Tidy leaves out a reference nobody has read when the message is a new one,
// so the step a person sees names no message that is not there.
func (t DraftReply) Tidy(ctx context.Context, raw json.RawMessage) json.RawMessage {
	all := map[string]json.RawMessage{}

	var a draftArgs

	if json.Unmarshal(raw, &all) != nil || json.Unmarshal(raw, &a) != nil || a.Answers == "" {
		return raw
	}

	ref, warning, err := t.Desk.meantReply(ctx, a.Answers, a.To)
	if err != nil || warning != "" || ref == a.Answers {
		return raw
	}

	if ref == "" {
		delete(all, "answers")
	} else {
		all["answers"], _ = json.Marshal(ref)
	}

	out, err := json.Marshal(all)
	if err != nil {
		return raw
	}

	return out
}

// localKey is maildesk.Key for a message in a folder on this computer.
func localKey(h netmail.Header) string {
	return maildesk.Key(decodeHeader(h.Get("From")), decodeHeader(h.Get("Subject")), h.Get("Date"), h.Get("Message-Id"))
}
