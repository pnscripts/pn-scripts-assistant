package tools

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/maildesk"
)

/*
 * What the Mail screen does to one message beyond reading the list: show all
 * of its headers, and move it to the spam folder. Both are pressed by its
 * owner in the window; neither is a tool the model can call.
 *
 * Every message is asked for by its reference AND its key (maildesk.Key): a
 * reference is a number in a folder, and the number may since name another
 * message. A message that no longer matches is refused (ErrMailMoved).
 */

// ErrMailMoved is a reference that now names another message, or none.
var ErrMailMoved = errors.New("that message is no longer where it was; read the mail again")

// ErrNotARef is a message reference that is none.
var ErrNotARef = errors.New("that is not the reference of a message; the mail tools show each message's own")

// ErrLocalReadOnly is Thunderbird's own folders: read here, changed only in
// Thunderbird.
var ErrLocalReadOnly = errors.New("mail read from Thunderbird on this computer is only read here; move it in Thunderbird")

func splitRef(ref string) (kind, box string, number int, err error) {
	kind, rest, _ := strings.Cut(ref, ":")

	box, num := rest, ""
	if i := strings.LastIndex(rest, ":"); i >= 0 {
		box, num = rest[:i], rest[i+1:]
	}

	number, convErr := strconv.Atoi(num)
	if convErr != nil || number < 1 || (kind != "imap" && kind != "local") || box == "" {
		return "", "", 0, fmt.Errorf("%q: %w", ref, ErrNotARef)
	}

	return kind, box, number, nil
}

func keyOf(m mail.Message) string { return maildesk.Key(m.From, m.Subject, m.Date, m.MessageID) }

// Headers is every header of one message as it came, and the message as the
// list knew it.
func (m MailDesk) Headers(_ context.Context, ref, key string) (string, error) {
	kind, box, number, err := splitRef(ref)
	if err != nil {
		return "", err
	}

	if kind == "imap" {
		if m.Account == nil || !m.Account().Configured() {
			return "", ErrNoMail
		}

		_, raw, err := mail.Headers(m.Account(), box, number, func(msg mail.Message) bool { return keyOf(msg) == key })
		if errors.Is(err, mail.ErrNotThatMessage) {
			return "", ErrMailMoved
		}

		return raw, err
	}

	profiles := m.Local.profiles()

	file, err := m.Local.folderFile(profiles, box)
	if err != nil {
		return "", err
	}

	starts, err := messageStarts(file)
	if err != nil {
		return "", err
	}

	if number > len(starts) {
		return "", ErrMailMoved
	}

	h, _, err := headersAt(file, starts[number-1])
	if err != nil {
		return "", err
	}

	if maildesk.Key(decodeHeader(h.Get("From")), decodeHeader(h.Get("Subject")), h.Get("Date"), h.Get("Message-Id")) != key {
		return "", ErrMailMoved
	}

	return rawHeadersAt(file, starts[number-1])
}

// rawHeadersAt is the header block of the message at offset, as written.
func rawHeadersAt(file string, offset int64) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return "", err
	}

	r := bufio.NewReader(io.LimitReader(f, 256<<10))

	_, _ = r.ReadString('\n') // the "From " separator

	var b strings.Builder

	for {
		line, err := r.ReadString('\n')
		if strings.TrimRight(line, "\r\n") == "" {
			break
		}

		b.WriteString(strings.TrimRight(line, "\r\n") + "\n")

		if err != nil {
			break
		}
	}

	return strings.TrimRight(b.String(), "\n"), nil
}

// Moved is a message moved to spam: where to, and the message as the
// server had it (not as the page described it).
type Moved struct {
	Folder  string
	From    string
	Subject string
}

// MoveToJunk moves one message to the spam folder.
func (m MailDesk) MoveToJunk(_ context.Context, ref, key string) (Moved, error) {
	kind, box, number, err := splitRef(ref)
	if err != nil {
		return Moved{}, err
	}

	if kind != "imap" {
		return Moved{}, ErrLocalReadOnly
	}

	if m.Account == nil || !m.Account().Configured() {
		return Moved{}, ErrNoMail
	}

	folder, msg, err := mail.MoveToJunk(m.Account(), box, number, func(msg mail.Message) bool { return keyOf(msg) == key })
	if errors.Is(err, mail.ErrNotThatMessage) {
		return Moved{}, ErrMailMoved
	}

	if err != nil {
		return Moved{}, err
	}

	return Moved{Folder: folder, From: msg.From, Subject: msg.Subject}, nil
}
