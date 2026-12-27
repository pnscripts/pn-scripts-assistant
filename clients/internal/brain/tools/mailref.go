package tools

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

/*
 * Which message a draft answers, when the model says that it answers one.
 *
 * The reference comes from the mail tools, and a small model fills the field
 * in whether or not there was a message: asked for a NEW mail, it gave the
 * example out of the tool's own description, the program went to the
 * incoming mailbox for it, and the draft was lost with the connection. So a
 * reference is believed only when this conversation has shown it. One it has
 * not shown never stops a draft that says who it is for; and where the
 * person asked for a reply, the draft says that it is tied to no message.
 */

// Shown is what the model has been shown in this conversation: the texts the
// tools gave back and what the person wrote, and the numbers of the messages
// it opened.
type Shown struct {
	Texts  []string
	Opened []int
}

type shownKey struct{}

// WithShown hands a call what the conversation has shown, gathered only when
// a tool asks.
func WithShown(ctx context.Context, s func() Shown) context.Context {
	return context.WithValue(ctx, shownKey{}, s)
}

// draftLine is this program's own line about a draft, which in 2.0.8 and
// before repeated the reference it was given, read or not.
var draftLine = regexp.MustCompile(`^\[(?:Keep a draft|Запазване на чернова|draft_reply\]|customer_reply\])`)

// mailList is a text that is a list of mail: other lists are numbered too.
// It begins with the step's own line, or with the tool's name in the turn
// that is still going on.
var mailList = regexp.MustCompile(`^\[(?:read_email\]|read_mailbox\]|List your recent email|Списък на последните ви имейли|List mail in|Списък на писмата)`)

// wasRead reports a reference this conversation has shown. A call that comes
// with no word of what was shown (the Mail page, a test of the tool alone)
// is believed.
func wasRead(ctx context.Context, ref string) bool {
	gather, told := ctx.Value(shownKey{}).(func() Shown)
	if !told {
		return true
	}

	_, _, number, err := splitRef(ref)
	if err != nil {
		return false
	}

	shown := gather()

	for _, n := range shown.Opened {
		if n == number {
			return true
		}
	}

	// The list of the newest mail gives the number alone.
	listed := regexp.MustCompile(`(?m)^` + strconv.Itoa(number) + `\. .*[:(]`)
	opened := regexp.MustCompile(`^\[(?:Read email|Read message|Прочитане на имейл|Прочитане на писмо) ` + strconv.Itoa(number) + `[\] ]`)

	for _, text := range shown.Texts {
		if draftLine.MatchString(text) {
			continue
		}

		if holdsRef(text, ref) || mailList.MatchString(text) && listed.MatchString(text) || opened.MatchString(text) {
			return true
		}
	}

	return false
}

// holdsRef finds a whole reference: imap:INBOX:1 is not in imap:INBOX:12.
func holdsRef(text, ref string) bool {
	for {
		i := strings.Index(text, ref)
		if i < 0 {
			return false
		}

		text = text[i+len(ref):]
		if text == "" || text[0] < '0' || text[0] > '9' {
			return true
		}
	}
}

var replyWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:reply|replying|respond|response|answer|write back|отговор|отговори|отговорете|отговориш|отвърни|отвърнете|върни отговор)(?:[^\p{L}]|$)`)

// asksForReply reports a person who asked for a reply, not for a new message.
func asksForReply(words string) bool { return replyWords.MatchString(words) }

// ErrNotRead is a reply to a message nobody has read here.
var ErrNotRead = errors.New("the message it answers was not read in this conversation: read the mail first and give the reference " +
	"shown with that message; for a new message leave answers out and say in to who it is for")

/*
 * meant is the message a draft answers, or none, and what must be said with
 * the draft when the person asked for a reply and there is none.
 */
func meantReply(ctx context.Context, answers, to string) (ref, warning string, err error) {
	ref = strings.Trim(strings.TrimSpace(answers), "[]`\"' ")

	if ref == "" || wasRead(ctx, ref) {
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
func (DraftReply) Tidy(ctx context.Context, raw json.RawMessage) json.RawMessage {
	all := map[string]json.RawMessage{}

	var a draftArgs

	if json.Unmarshal(raw, &all) != nil || json.Unmarshal(raw, &a) != nil || a.Answers == "" {
		return raw
	}

	ref, warning, err := meantReply(ctx, a.Answers, a.To)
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
