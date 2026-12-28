package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/care"
	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/maildesk"
	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/polish"
	"pn-scripts-assistant/internal/brain/scam"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The mail desk: what came in, sorted, and replies that wait for a yes.
 *
 * Three tools, split by what they can do. The digest reads headers and
 * changes nothing. Drafting keeps a reply in the brain's own list and sends
 * nothing, so it needs no approval. Sending a draft is the one that speaks in
 * its owner's name: it shows the whole message, asks every time (even when
 * everything else is allowed — see Consent), and sends exactly that draft
 * once.
 */

// DraftBook is the drafts list, as much of the store as these need.
type DraftBook interface {
	AddDraft(to, subject, body, answers, warning string) (store.Draft, error)
	AddDraftAnswering(to, subject, body, answers, key, warning string) (store.Draft, error)
	DraftFiles(id int64, withData bool) ([]store.DraftFile, error)
	Drafts(status string, limit int) ([]store.Draft, error)
	Draft(id int64) (store.Draft, error)
	ClaimDraft(id int64) (store.Draft, error)
	ClaimDraftOnce(id int64, tried string) (store.Draft, error)
	SentDraft(id int64, note string) error
	FailedDraft(id int64, note string) error
	UnconfirmedDraft(id int64, note string) error

	// ChangeDraft rewrites a waiting draft: the polished words the owner
	// approved are written into it as it is sent (see sendDraft).
	ChangeDraft(id int64, to, subject, body string) (store.Draft, error)
}

// MailDesk is where mail is read from and drafts are kept.
type MailDesk struct {
	// Account is the mail server, asked when used; not configured means
	// none.
	Account func() mail.Account

	// Local reads Thunderbird's own folders on this machine.
	Local ReadMailbox

	Drafts DraftBook
	Lookup func() scam.Lookup

	// Owner is the name of the person the assistant works for: who a reader
	// sees a message as coming from when the address does not say. Nil is
	// not known.
	Owner func() string
}

func (m MailDesk) look() scam.Lookup {
	if m.Lookup == nil {
		return nil
	}

	return m.Lookup()
}

// Collect reads the newest messages from the mail server, or from
// Thunderbird's inbox when there is no server; which one is said.
func (m MailDesk) Collect(ctx context.Context, count int) ([]maildesk.Item, string, error) {
	if count <= 0 {
		count = 60
	}

	if m.Account != nil {
		if account := m.Account(); account.Configured() {
			list, err := mail.Recent(account, "INBOX", count)
			if err != nil {
				return nil, "", err
			}

			out := make([]maildesk.Item, 0, len(list))

			for _, msg := range list {
				out = append(out, maildesk.Item{
					Ref: "imap:INBOX:" + strconv.Itoa(msg.Number), From: msg.From, ReplyTo: msg.ReplyTo,
					Subject: msg.Subject, Date: msg.Date, Seen: msg.Seen, Bulk: msg.Bulk, MessageID: msg.MessageID,
				})
			}

			return out, SourceServer, nil
		}
	}

	items, err := m.Local.inbox(ctx, count)
	if err != nil {
		return nil, "", err
	}

	return items, SourceThunderbird, nil
}

// Where mail was read from.
const (
	SourceServer      = "server"
	SourceThunderbird = "thunderbird"
)

func sourceWords(source string) string {
	if source == SourceServer {
		return "your mail server"
	}

	return "Thunderbird on this computer"
}

// ErrNoMail is a desk with no mailbox to read.
var ErrNoMail = errors.New("there is no mailbox to read: set up your mail account under Settings, or use Thunderbird on this computer")

// inbox is the newest messages of every Thunderbird inbox — one per
// account, and Local Folders — newest first.
func (r ReadMailbox) inbox(ctx context.Context, count int) ([]maildesk.Item, error) {
	profiles := r.profiles()
	if len(profiles) == 0 {
		return nil, ErrNoMail
	}

	var folders []string

	for _, p := range profiles {
		for _, f := range mailFolders(p) {
			if last := f[strings.LastIndex(f, "/")+1:]; strings.EqualFold(last, "inbox") {
				folders = append(folders, f)
			}
		}
	}

	if len(folders) == 0 {
		return nil, ErrNoMail
	}

	var out []maildesk.Item

	for _, folder := range folders {
		file, err := r.folderFile(profiles, folder)
		if err != nil {
			continue
		}

		starts, err := messageStarts(file)
		if err != nil {
			continue
		}

		taken := 0

		for i := len(starts) - 1; i >= 0 && taken < count; i-- {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}

			h, deleted, err := headersAt(file, starts[i])
			if err != nil || deleted {
				continue
			}

			status, _ := strconv.ParseUint(strings.TrimSpace(h.Get("X-Mozilla-Status")), 16, 32)

			bulk := h.Get("List-Unsubscribe") != "" || h.Get("List-Id") != ""
			if p := strings.ToLower(h.Get("Precedence")); p == "bulk" || p == "list" || p == "junk" {
				bulk = true
			}

			if a := h.Get("Auto-Submitted"); a != "" && !strings.EqualFold(a, "no") {
				bulk = true
			}

			out = append(out, maildesk.Item{
				Ref: "local:" + folder + ":" + strconv.Itoa(i+1), From: decodeHeader(h.Get("From")),
				ReplyTo: decodeHeader(h.Get("Reply-To")), Subject: decodeHeader(h.Get("Subject")),
				Date: h.Get("Date"), Seen: status&0x1 != 0, Bulk: bulk, MessageID: h.Get("Message-Id"),
			})
			taken++
		}
	}

	return out, nil
}

// original is the headers of the message a ref names.
func (m MailDesk) original(_ context.Context, ref string) (maildesk.Item, error) {
	// The folder may hold anything, so the number is after the last colon.
	kind, rest, _ := strings.Cut(ref, ":")

	box, number := rest, ""
	if i := strings.LastIndex(rest, ":"); i >= 0 {
		box, number = rest[:i], rest[i+1:]
	}

	n, err := strconv.Atoi(number)
	if err != nil || n < 1 {
		return maildesk.Item{}, fmt.Errorf("%q: %w", ref, ErrNotARef)
	}

	switch kind {
	case "imap":
		if m.Account == nil || !m.Account().Configured() {
			return maildesk.Item{}, ErrNoMail
		}

		msg, err := mail.Read(m.Account(), box, n)
		if err != nil {
			return maildesk.Item{}, err
		}

		return maildesk.Item{Ref: ref, From: msg.From, ReplyTo: msg.ReplyTo, Subject: msg.Subject, Date: msg.Date,
			MessageID: msg.MessageID}, nil
	case "local":
		profiles := m.Local.profiles()

		file, err := m.Local.folderFile(profiles, box)
		if err != nil {
			return maildesk.Item{}, err
		}

		starts, err := messageStarts(file)
		if err != nil || n > len(starts) {
			return maildesk.Item{}, fmt.Errorf("there is no message %d in %s", n, box)
		}

		h, _, err := headersAt(file, starts[n-1])
		if err != nil {
			return maildesk.Item{}, err
		}

		return maildesk.Item{Ref: ref, From: decodeHeader(h.Get("From")), ReplyTo: decodeHeader(h.Get("Reply-To")),
			Subject: decodeHeader(h.Get("Subject")), Date: h.Get("Date"), MessageID: h.Get("Message-Id")}, nil
	}

	return maildesk.Item{}, fmt.Errorf("%q: %w", ref, ErrNotARef)
}

// MailDigest sums up new mail.
type MailDigest struct{ Desk MailDesk }

func (MailDigest) Name() string { return "mail_digest" }
func (MailDigest) Risk() Risk   { return Safe }

func (MailDigest) Cues() []string {
	return []string{"mail", "email", "e-mail", "inbox", "messages", "digest", "поща", "имейл", "писма", "съобщения", "входящ"}
}

func (MailDigest) Description() string {
	return "Sum up new mail since a number of hours ago (default 24): what looks suspicious (scam check), " +
		"what needs a reply, what is from people, and newsletters and notifications by sender, from the " +
		"headers, without opening anything. Each line begins with its reference in square brackets, to " +
		"read it or draft a reply. Also says how many drafted replies wait to be sent."
}

func (MailDigest) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"hours": {"type": "integer", "description": "How far back, in hours; default 24"}
		}
	}`)
}

func (x MailDigest) Summarize(args json.RawMessage) string { return x.SummarizeIn(args, "en") }

func (MailDigest) SummarizeIn(_ json.RawMessage, lang string) string {
	return Say(lang, "Sum up new mail", "Обобщение на новата поща")
}

func (t MailDigest) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct {
		Hours int `json:"hours"`
	}

	if err := someArgsOf(raw, &a); err != nil {
		return "", err
	}

	d, source, err := t.Desk.Digest(ctx, a.Hours)
	if err != nil {
		return "", err
	}

	var b strings.Builder

	fmt.Fprintf(&b, "From %s: %d messages in the last %d hours, %d not opened.\n",
		sourceWords(source), d.Total, hoursOr(a.Hours), d.Unseen)

	group := func(title string, list []maildesk.Item, scams bool) {
		if len(list) == 0 {
			return
		}

		fmt.Fprintf(&b, "\n%s (%d):\n", title, len(list))

		for _, it := range list {
			saw(ctx, it.Ref, t.Desk.accountOf(it.Ref), maildesk.Key(it.From, it.Subject, it.Date, it.MessageID))

			fmt.Fprintf(&b, "- [%s] %s: %s", it.Ref, maildesk.Name(it.From), it.Subject)

			if scams {
				fmt.Fprintf(&b, " (%s)", it.Scam)
			}

			b.WriteString("\n")
		}
	}

	group("Suspicious, do not act on these without checking", d.Suspicious, true)
	group("Needs a reply", d.Reply, false)
	group("From people", d.People, false)

	if len(d.Bulk) > 0 {
		fmt.Fprintf(&b, "\nNewsletters and notifications (%d): %s\n", len(d.Bulk), strings.Join(maildesk.Senders(d.Bulk, 8), ", "))
	}

	if d.Total == 0 {
		b.WriteString("\nNothing new.\n")
	}

	if t.Desk.Drafts != nil {
		if waiting, err := t.Desk.Drafts.Drafts(store.DraftWaiting, 50); err == nil && len(waiting) > 0 {
			fmt.Fprintf(&b, "\n%d drafted replies are waiting for a yes on the Mail page.\n", len(waiting))
		}
	}

	return b.String(), nil
}

func hoursOr(h int) int {
	if h <= 0 {
		return 24
	}

	return h
}

// Digest is new mail sorted, and where it was read from.
func (m MailDesk) Digest(ctx context.Context, hours int) (maildesk.Digest, string, error) {
	items, source, err := m.Collect(ctx, 0)
	if err != nil {
		return maildesk.Digest{}, "", err
	}

	// From the headers alone: a digest of sixty messages is not sixty
	// questions about their senders to the network. See maildesk.Sort.
	return maildesk.Sort(items, time.Now().Add(-time.Duration(hoursOr(hours))*time.Hour), nil), source, nil
}

// DraftReply keeps a reply, or a new message, waiting for its owner's yes.
type DraftReply struct{ Desk MailDesk }

func (DraftReply) Name() string { return "draft_reply" }

// Safe: it sends nothing. A draft is the assistant's own note until its
// owner sends it with send_draft or from the Mail page.
func (DraftReply) Risk() Risk { return Safe }

func (DraftReply) Cues() []string {
	return []string{"reply", "answer", "draft", "write to", "email", "mail", "отговор", "отговори", "чернова", "напиши", "писмо", "имейл"}
}

func (DraftReply) Description() string {
	return "Write a reply (or a new message the owner wants only as a draft) and keep it as a draft waiting " +
		"for the owner's yes; nothing is sent. Asked to send a new message, call send_mail instead: it shows " +
		"the owner the message and asks. To reply to a message read in this conversation give answers, " +
		"the reference read_mail showed with it: the " +
		"address and the subject are taken from it and the scam check's verdict is kept with the draft. " +
		"Write in the language and tone of the message, as the owner would. Send it only with send_mail, " +
		"after the owner agrees to that exact text."
}

func (DraftReply) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"answers": {"type": "string", "description": "Only for a reply: the reference read_mail showed with that message. Leave out for a new message"},
			"to": {"type": "string", "description": "Who it is for; taken from the message when answers is given"},
			"subject": {"type": "string", "description": "Subject; Re: and the original subject by default"},
			"body": {"type": "string", "description": "What the message says"}
		},
		"required": ["body"]
	}`)
}

type draftArgs struct {
	Answers string `json:"answers"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	ID      int64  `json:"id"`

	// Seen is the fingerprint of the draft as the owner was shown it when
	// asked; see SendDraft.Pin.
	Seen string `json:"seen,omitempty"`

	// Tried is the try nobody confirmed that the owner was told of when
	// asked (store.Draft.Tried); empty when there was none.
	Tried string `json:"tried,omitempty"`

	// Polished is the draft's words after the last look (SendDraft.Polish),
	// shown in the question and written into the draft only when it is sent.
	Polished string `json:"polished,omitempty"`
}

func (x DraftReply) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (DraftReply) SummarizeIn(raw json.RawMessage, lang string) string {
	var a draftArgs

	_ = json.Unmarshal(raw, &a)

	// To whom, as a person reads it; the reference of the message it answers
	// says nothing to them, and only stands where there is no address yet.
	to := strings.TrimSpace(a.To)
	if to == "" {
		to = Say(lang, "the sender of the message it answers", "подателя на писмото, на което отговаря")
	}

	return fmt.Sprintf(Say(lang, "Keep a draft to %s (not sent)\n\n%s", "Запазване на чернова до %s (не се изпраща)\n\n%s"), to, first(a.Body, 400))
}

func (t DraftReply) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a draftArgs

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	dr, warning, err := t.Desk.keepAsked(ctx, a.Answers, a.To, a.Subject, a.Body)
	if err != nil {
		return "", err
	}

	out := fmt.Sprintf("Draft %d kept for %s, subject %q. Nothing has been sent: it waits on the Mail page "+
		"for the owner's yes, or send_mail after they agree to this exact text.", dr.ID, dr.To, dr.Subject)

	if warning != "" {
		out += "\nWarning kept with the draft, about the message it answers: " + warning
	}

	return out, nil
}

// keepAsked is Keep for a call the model made: the message it says it answers
// is believed only when it was read in this conversation (mailref.go).
func (m MailDesk) keepAsked(ctx context.Context, answers, to, subject, body string) (store.Draft, string, error) {
	ref, warning, err := m.meantReply(ctx, answers, to)
	if err != nil {
		return store.Draft{}, "", err
	}

	return m.keep(ctx, ref, to, subject, body, warning)
}

/*
 * Keep files a draft: to the sender of the message it answers (answers is
 * its reference, as the digest shows it) unless to is given, with Re: and its
 * subject, and with the scam check's verdict on that message kept beside
 * it. Nothing is sent. Shared by draft_reply and customer replies.
 */
func (m MailDesk) Keep(ctx context.Context, answers, to, subject, body string) (store.Draft, string, error) {
	return m.keep(ctx, answers, to, subject, body, "")
}

func (m MailDesk) keep(ctx context.Context, answers, to, subject, body, warning string) (store.Draft, string, error) {
	if strings.TrimSpace(body) == "" {
		return store.Draft{}, "", fmt.Errorf("a draft needs something to say")
	}

	if m.Drafts == nil {
		return store.Draft{}, "", fmt.Errorf("drafts cannot be kept here")
	}

	var about, key string

	if answers != "" {
		orig, err := m.original(ctx, answers)
		if err != nil {
			return store.Draft{}, "", err
		}

		// Still the message that was seen: a yes may come much later.
		if was, ok := m.seen(ctx, answers); ok && was.Key != "" &&
			was.Key != maildesk.Key(orig.From, orig.Subject, orig.Date, orig.MessageID) {
			return store.Draft{}, "", ErrMovedOn
		}

		verdict := scam.Check(scam.Message{From: orig.From, ReplyTo: orig.ReplyTo, Subject: orig.Subject}, m.look())

		if to == "" {
			to = maildesk.Address(orig.From)

			// A reply goes where the sender asked — unless that is exactly
			// what the scam check is worried about.
			if orig.ReplyTo != "" && !verdict.Warns() {
				to = maildesk.Address(orig.ReplyTo)
			}
		}

		if subject == "" {
			subject = maildesk.ReplySubject(orig.Subject)
		}

		about = fmt.Sprintf("%s: %s, %s", orig.From, orig.Subject, orig.Date)
		key = maildesk.Key(orig.From, orig.Subject, orig.Date, orig.MessageID)

		if verdict.Warns() {
			warning = verdict.String()
		}
	}

	if strings.TrimSpace(to) == "" {
		return store.Draft{}, "", fmt.Errorf("say who the message is for, or which message it answers")
	}

	dr, err := m.Drafts.AddDraftAnswering(to, subject, body, about, key, warning)

	return dr, warning, err
}

/*
 * Pinning is a tool whose approval must hold what the question showed.
 *
 * Called when a call is put in front of the owner; what it returns is stored
 * as the call's arguments and is what runs after the yes.
 */
type Pinning interface {
	Pin(args json.RawMessage) json.RawMessage
}

// SendDraft sends one draft, as it stands, after the owner's yes.
type SendDraft struct{ Desk MailDesk }

/*
 * ForApprover is the draft for somebody else's approval: where it goes,
 * its subject and the names of what is attached first, then its text.
 * A draft that cannot be read says so in the head: nobody approves a
 * mail they were shown nothing of without knowing that.
 */
func (t SendDraft) ForApprover(raw json.RawMessage) (string, string) {
	var a draftArgs

	_ = json.Unmarshal(raw, &a)

	if t.Desk.Drafts == nil {
		return fmt.Sprintf("Draft %d (it could not be read)", a.ID), ""
	}

	dr, err := t.Desk.Drafts.Draft(a.ID)
	if err != nil {
		return fmt.Sprintf("Draft %d (it could not be read)", a.ID), ""
	}

	head := "To: " + dr.To + ". Subject: " + dr.Subject

	if files, err := t.Desk.Drafts.DraftFiles(a.ID, false); err == nil && len(files) > 0 {
		names := make([]string, len(files))
		for i, f := range files {
			names[i] = f.Name
		}

		head += ". Attached: " + strings.Join(names, ", ")
	}

	if dr.Status == store.DraftUnconfirmed {
		head += ". It may have been sent already: the mail server did not confirm it"
	}

	if dr.Warning != "" {
		head += ". Warning about the message this answers: " + dr.Warning
	}

	body := dr.Body
	if a.Polished != "" {
		body = a.Polished
	}

	return head, body
}

func (SendDraft) Name() string { return "send_draft" }

// Mutating, and asked every time: see Consent.
func (SendDraft) Risk() Risk { return Mutating }

func (SendDraft) Consent(json.RawMessage) string { return "sending a message in your name" }

func (SendDraft) Cues() []string {
	return []string{"send", "draft", "изпрати", "чернова"}
}

func (SendDraft) Description() string {
	return "Send one waiting draft by its number, exactly as it stands, from the owner's mail account. " +
		"The owner sees the whole message and must agree each time."
}

func (SendDraft) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {"id": {"type": "integer", "description": "The draft's number"}},
		"required": ["id"]
	}`)
}

// Summarize shows the whole draft as it will go: the approval is for these
// words to this person, not for "a reply to Anna".
func (t SendDraft) Summarize(raw json.RawMessage) string { return t.SummarizeIn(raw, "en") }

func (t SendDraft) SummarizeIn(raw json.RawMessage, lang string) string {
	var a draftArgs

	_ = json.Unmarshal(raw, &a)

	if t.Desk.Drafts == nil {
		return fmt.Sprintf(Say(lang, "Send draft %d", "Изпращане на чернова %d"), a.ID)
	}

	dr, err := t.Desk.Drafts.Draft(a.ID)
	if err != nil {
		return fmt.Sprintf(Say(lang, "Send draft %d (it could not be read: %v)", "Изпращане на чернова %d (тя не можа да бъде прочетена: %v)"), a.ID, err)
	}

	body := dr.Body
	if a.Polished != "" {
		body = a.Polished
	}

	head := fmt.Sprintf(Say(lang, "Send to %s\nSubject: %s\n\n%s", "Изпращане до %s\nТема: %s\n\n%s"), dr.To, dr.Subject, body)

	if files, err := t.Desk.Drafts.DraftFiles(a.ID, false); err == nil && len(files) > 0 {
		names := make([]string, len(files))
		for i, f := range files {
			names[i] = f.Name
		}

		head += "\n\n" + Say(lang, "Attached: ", "Прикачени: ") + strings.Join(names, ", ")
	}

	if dr.Status == store.DraftUnconfirmed {
		head = Say(lang, "It may have been sent already: the mail server did not confirm it. Look in your Sent folder first.\n\n",
			"Може вече да е изпратено: пощенският сървър не го потвърди. Първо погледнете в папката с изпратени.\n\n") + head
	}

	if dr.Warning != "" {
		head = Say(lang, "WARNING about the message this answers: ", "ПРЕДУПРЕЖДЕНИЕ за съобщението, на което се отговаря: ") +
			dr.Warning + "\n\n" + head
	}

	return head
}

/*
 * Pin ties the approval to the words it showed.
 *
 * The question shows the draft as it stands when asked, and the yes may come
 * minutes later. In between the draft can be edited — on the Mail page, or by
 * anything else that can reach it — and the yes would then send words the
 * owner never saw. So the fingerprint of what was shown travels with the
 * approval, and a draft that no longer matches it is not sent.
 */
func (t SendDraft) Pin(raw json.RawMessage) json.RawMessage {
	var a draftArgs

	if json.Unmarshal(raw, &a) != nil || t.Desk.Drafts == nil {
		return raw
	}

	dr, err := t.Desk.Drafts.Draft(a.ID)
	if err != nil {
		return raw
	}

	pin := map[string]any{"id": a.ID, "seen": fingerprintWith(t.Desk, dr)}
	if a.Polished != "" {
		pin["polished"] = a.Polished
	}

	// And to what it said of an earlier try: a yes to a sending is no yes to
	// a second one.
	if tried := dr.Tried(); tried != "" {
		pin["tried"] = tried
	}

	pinned, err := json.Marshal(pin)
	if err != nil {
		return raw
	}

	return pinned
}

func fingerprint(dr store.Draft) string {
	sum := sha256.Sum256([]byte(dr.To + "\x00" + dr.Subject + "\x00" + dr.Body))

	return hex.EncodeToString(sum[:16])
}

/*
 * fingerprintWith is fingerprint with the draft's files: a file added or
 * taken off after the question was shown is a change like any other. A
 * draft without files keeps the fingerprint it always had.
 */
func fingerprintWith(desk MailDesk, dr store.Draft) string {
	files, err := desk.Drafts.DraftFiles(dr.ID, false)
	if err != nil || len(files) == 0 {
		return fingerprint(dr)
	}

	var b strings.Builder

	b.WriteString(dr.To + "\x00" + dr.Subject + "\x00" + dr.Body)

	for _, f := range files {
		fmt.Fprintf(&b, "\x00%d\x00%s\x00%d", f.ID, f.Name, f.Size)
	}

	sum := sha256.Sum256([]byte(b.String()))

	return hex.EncodeToString(sum[:16])
}

func (t SendDraft) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a draftArgs

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	return sendDraft(t.Desk, a.ID, a.Seen, a.Polished, &a.Tried)
}

/*
 * SendWaitingDraft sends a draft once: it is claimed first, so a second
 * press or a second call finds nothing to send, and its outcome is recorded
 * on it. Shared by the tool and the Mail page's Send button. One that may
 * have gone already is sent too: its person was asked again.
 */
func SendWaitingDraft(desk MailDesk, id int64) (string, error) {
	return sendDraft(desk, id, "", "", nil)
}

// SendDraftOnce is SendWaitingDraft for a press nobody was asked again
// about: one that may have gone already is not sent (store.ErrMayHaveGone).
func SendDraftOnce(desk MailDesk, id int64) (string, error) {
	return sendDraft(desk, id, "", "", new(string))
}

/*
 * DraftCanGo is why a waiting draft could not be sent as it stands, before
 * anything is done: it is not waiting, a question or a placeholder is still
 * in it, or no mailbox is set up. The same reasons as sending itself gives.
 */
func DraftCanGo(desk MailDesk, id int64) error {
	if desk.Drafts == nil {
		return fmt.Errorf("drafts cannot be kept here")
	}

	dr, err := desk.Drafts.Draft(id)
	if err != nil {
		return fmt.Errorf("draft %d: %w", id, err)
	}

	if dr.Status != store.DraftWaiting && dr.Status != store.DraftFailed && dr.Status != store.DraftUnconfirmed {
		return fmt.Errorf("draft %d: %w", id, store.ErrNoDraft)
	}

	if care.HasGaps(dr.Body) {
		return errDraftGaps(id)
	}

	if desk.Account == nil || !desk.Account().Configured() {
		return errNoSending
	}

	if r := polish.Polish(polish.Draft{Text: dr.Body}, time.Now()); r.Blocking {
		return fmt.Errorf("draft %d was not sent: %s", id, blockingWords(r))
	}

	return nil
}

// notAgain refuses a second sending to a yes that was given to the first.
func notAgain(id int64) error {
	return fmt.Errorf("draft %d was not sent again (%w): the yes was given before that was known, and %s", id, store.ErrMayHaveGone, notdone.EarlierUnsure)
}

func errDraftGaps(id int64) error {
	return fmt.Errorf("draft %d still has a question for you marked [[…]]; fill it in on the Mail page first", id)
}

var errNoSending = errors.New("sending needs your mail account set up under Settings; the draft is kept, " +
	"and its text can be copied into your mail program")

// errDraftChanged is a draft edited after the owner was asked about it.
var errDraftChanged = errors.New("it was changed after you were asked; ask me to send it again so you see the new words")

// sendDraft sends one. tried is the unconfirmed try the yes was told of
// (store.DB.ClaimDraftOnce), nil for a yes to whatever came before.
func sendDraft(desk MailDesk, id int64, seen, polished string, tried *string) (string, error) {
	if desk.Drafts == nil {
		return "", fmt.Errorf("drafts cannot be kept here")
	}

	/*
	 * A customer reply with a question still in it for its owner — [[ASK:
	 * …]] — is not finished, and sending it would show the customer the
	 * note. It stays waiting until the gap is filled.
	 */
	if waiting, err := desk.Drafts.Draft(id); err == nil && care.HasGaps(waiting.Body) {
		return "", errDraftGaps(id)
	} else if err == nil && seen != "" && fingerprintWith(desk, waiting) != seen {
		return "", fmt.Errorf("draft %d was not sent: %w", id, errDraftChanged)
	} else if err == nil && tried != nil && waiting.Tried() != "" && waiting.Tried() != *tried {
		return "", notAgain(id)
	}

	if desk.Account == nil || !desk.Account().Configured() {
		return "", errNoSending
	}

	/*
	 * The polished words the owner approved go into the draft now, as it is
	 * sent — never before the yes, so a draft that is not sent keeps its
	 * own words. Only onto the draft they were shown (seen, above).
	 */
	if polished != "" {
		waiting, err := desk.Drafts.Draft(id)
		if err != nil {
			return "", fmt.Errorf("draft %d: %w", id, err)
		}

		changed, err := desk.Drafts.ChangeDraft(id, waiting.To, waiting.Subject, polished)
		if err != nil {
			return "", fmt.Errorf("draft %d was not sent: %w", id, err)
		}

		if seen != "" {
			seen = fingerprintWith(desk, changed)
		}

		// The change moved the moment it is known by.
		if tried != nil && *tried != "" {
			now := changed.Tried()
			tried = &now
		}
	}

	var (
		dr  store.Draft
		err error
	)

	if tried == nil {
		dr, err = desk.Drafts.ClaimDraft(id)
	} else {
		dr, err = desk.Drafts.ClaimDraftOnce(id, *tried)
	}

	if errors.Is(err, store.ErrMayHaveGone) {
		return "", notAgain(id)
	}

	if errors.Is(err, store.ErrBeingSent) {
		return "", fmt.Errorf("draft %d was not sent a second time (%w), and %s", id, err, notdone.EarlierUnsure)
	}

	if err != nil {
		return "", fmt.Errorf("draft %d: %w", id, err)
	}

	// Checked again on what was claimed: an edit can land between the two.
	if seen != "" && fingerprintWith(desk, dr) != seen {
		_ = desk.Drafts.FailedDraft(id, errDraftChanged.Error())

		return "", fmt.Errorf("draft %d was not sent: %w", id, errDraftChanged)
	}

	var to []string

	for _, address := range strings.Split(dr.To, ",") {
		if address = strings.TrimSpace(address); address != "" {
			to = append(to, address)
		}
	}

	// A placeholder left in ("[Name]") never reaches a reader.
	if r := polish.Polish(polish.Draft{Text: dr.Body}, time.Now()); r.Blocking {
		_ = desk.Drafts.FailedDraft(id, "not sent: "+blockingWords(r))

		return "", fmt.Errorf("draft %d was not sent: %s", id, blockingWords(r))
	}

	/*
	 * The files are read after the claim: from then on none can be added or
	 * taken off, so what goes is what was there when Send was pressed.
	 */
	stored, err := desk.Drafts.DraftFiles(id, true)
	if err != nil {
		_ = desk.Drafts.FailedDraft(id, err.Error())

		return "", fmt.Errorf("draft %d was not sent: its files could not be read: %w", id, err)
	}

	files := make([]mail.Attachment, len(stored))
	for i, f := range stored {
		files[i] = mail.Attachment{Name: f.Name, Type: f.Kind, Data: f.Data}
	}

	said, err := mail.SendWith(desk.Account(), to, dr.Subject, dr.Body, files)
	if err != nil {
		if errors.Is(err, mail.ErrUnconfirmed) {
			_ = desk.Drafts.UnconfirmedDraft(id, err.Error())

			return "", fmt.Errorf("draft %d: %w", id, err)
		}

		_ = desk.Drafts.FailedDraft(id, err.Error())

		if after, is := desk.Drafts.Draft(id); is == nil && after.Status == store.DraftUnconfirmed {
			return "", fmt.Errorf("draft %d was not sent this time (%w), and %s", id, err, notdone.EarlierUnsure)
		}

		return "", fmt.Errorf("draft %d was not sent: %w", id, err)
	}

	said = SentAs(said, desk.Account().From, to, dr.Subject, dr.Body, time.Now())

	_ = desk.Drafts.SentDraft(id, said)

	return fmt.Sprintf("Sent draft %d to %s. %s", id, dr.To, said), nil
}
