package mail

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/aidisclosure"
)

/*
 * Sending.
 *
 * net/smtp is in the standard library and does the whole job, so this is mostly
 * about the parts it deliberately leaves to the caller: encoding a subject that
 * is not ASCII, refusing to talk to a server that will not encrypt, and
 * checking the addresses before rather than after connecting.
 */

// Send delivers one message and returns what was sent.
func Send(a Account, to []string, subject, body string) (string, error) {
	return SendWith(a, to, subject, body, nil)
}

// Attachment is a file that goes with a message.
type Attachment struct {
	Name string
	// Type is its media type ("application/pdf"); empty is plain bytes.
	Type string
	Data []byte
}

// MostAttached is the most all the files of one message may weigh together:
// many mail servers refuse a message of more than 20 MB, and base64 makes
// every file a third larger on the way.
const MostAttached = 14 << 20

// SendWith delivers one message with its files, and returns what was sent.
func SendWith(a Account, to []string, subject, body string, files []Attachment) (string, error) {
	if !a.Configured() {
		return "", errNotSetUp
	}

	if len(to) == 0 {
		return "", fmt.Errorf("say who it is for")
	}

	from := a.From
	if from == "" {
		from = a.User
	}

	// Checked here rather than discovered as a server error halfway through,
	// which arrives as a numeric code nobody can act on.
	for _, address := range append([]string{from}, to...) {
		if _, err := mail.ParseAddress(address); err != nil {
			return "", fmt.Errorf("%q is not an email address", address)
		}
	}

	host, err := sendingHost(a)
	if err != nil {
		return "", err
	}

	port := a.SMTPPort
	if port == 0 {
		port = 587
	}

	total := 0
	for _, f := range files {
		total += len(f.Data)
	}

	if total > MostAttached {
		return "", fmt.Errorf("the attached files weigh %d MB together, more than the %d MB a message can carry",
			(total+(1<<20)-1)>>20, MostAttached>>20)
	}

	message := composeWith(from, to, subject, body, files)

	if err := deliver(host, port, a.User, a.Password, from, to, []byte(message), a.Roots); err != nil {
		return "", err
	}

	said := fmt.Sprintf("Sent to %s: %s", strings.Join(to, ", "), subject)

	if len(files) > 0 {
		names := make([]string, len(files))
		for i, f := range files {
			names[i] = f.Name
		}

		said += " (attached: " + strings.Join(names, ", ") + ")"
	}

	return said, nil
}

/*
 * sendingHost is the server mail goes out through.
 *
 * Left blank, it used to be the reading server, which is wrong for nearly
 * every provider: Gmail reads on imap.gmail.com and sends on smtp.gmail.com,
 * and imap.gmail.com does not answer on 587 at all. The convention those
 * names follow is common enough to rely on, so imap.<domain> becomes
 * smtp.<domain>. Any other name is not guessed at — a wrong guess sends the
 * password to a server nobody chose — and the error says what to fill in.
 */
func sendingHost(a Account) (string, error) {
	if host := strings.TrimSpace(a.SMTPHost); host != "" {
		return host, nil
	}

	host := strings.TrimSpace(a.Host)
	if len(host) > len("imap.") && strings.EqualFold(host[:len("imap.")], "imap.") {
		return "smtp." + host[len("imap."):], nil
	}

	return "", fmt.Errorf("there is no outgoing server: fill in Outgoing server (SMTP) "+
		"under Mailbox in Settings, because %s is only for reading mail", host)
}

// compose builds the message.
//
// The subject is encoded whenever it is not ASCII, because a raw non-ASCII
// header is not legal and different servers mangle it differently — and the
// owner of this brain writes in Bulgarian, so that is the ordinary case here
// rather than the exception.
func compose(from string, to []string, subject, body string) string {
	return composeWith(from, to, subject, body, nil)
}

// composeWith is compose with files: multipart/mixed, the text first and
// each file after it in base64, its name said the way RFC 2231 says names
// in any alphabet.
func composeWith(from string, to []string, subject, body string, files []Attachment) string {
	var b strings.Builder

	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + strings.Join(to, ", ") + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: " + messageID(from) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")

	boundary := ""
	if len(files) > 0 {
		random := make([]byte, 12)
		_, _ = rand.Read(random)
		boundary = "pn-" + hex.EncodeToString(random)
		b.WriteString(`Content-Type: multipart/mixed; boundary="` + boundary + `"` + "\r\n")
	} else {
		b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	}

	/*
	 * Marked as written with an AI, in the headers rather than the words.
	 *
	 * Everything this sends was written with the model and approved by its
	 * owner, word for word; EU AI Act article 50(2) asks for the mark to be
	 * machine-readable, and the approved body is not the place to add words
	 * the owner did not see. See the aidisclosure package.
	 */
	b.WriteString(aidisclosure.MailHeader + ": " + aidisclosure.MailValue + "\r\n")
	b.WriteString("\r\n")

	// Lone newlines are not legal line endings in a message.
	text := strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")

	if boundary == "" {
		b.WriteString(text)

		return b.String()
	}

	b.WriteString("--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(text + "\r\n")

	for _, f := range files {
		kind := f.Type
		// message/* and multipart/* may not travel in base64 (RFC 2046):
		// such a file goes as plain bytes.
		if base, _, err := mime.ParseMediaType(kind); err != nil || kind == "" || strings.ContainsAny(kind, "\r\n") ||
			strings.HasPrefix(base, "message/") || strings.HasPrefix(base, "multipart/") {
			kind = "application/octet-stream"
		}

		name := strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
				return -1
			}

			return r
		}, f.Name)
		if name == "" {
			name = "file"
		}

		b.WriteString("--" + boundary + "\r\n")
		b.WriteString("Content-Type: " + mime.FormatMediaType(kind, map[string]string{"name": name}) + "\r\n")
		b.WriteString("Content-Disposition: " + mime.FormatMediaType("attachment", map[string]string{"filename": name}) + "\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")

		encoded := base64.StdEncoding.EncodeToString(f.Data)
		for len(encoded) > 76 {
			b.WriteString(encoded[:76] + "\r\n")
			encoded = encoded[76:]
		}

		b.WriteString(encoded + "\r\n")
	}

	b.WriteString("--" + boundary + "--\r\n")

	return b.String()
}

/*
 * messageID names one message, as RFC 5322 section 3.6.4 asks every message to
 * be named.
 *
 * Without one, some servers add their own and some spam filters count the
 * absence against the sender. The right-hand side is the sender's own domain,
 * and the left-hand side is random, so two messages never share a name.
 */
func messageID(from string) string {
	domain := "localhost"

	if address, err := mail.ParseAddress(from); err == nil {
		if at := strings.LastIndex(address.Address, "@"); at >= 0 && at < len(address.Address)-1 {
			domain = address.Address[at+1:]
		}
	}

	random := make([]byte, 16)
	_, _ = rand.Read(random) // crypto/rand.Read does not fail on supported systems.

	return "<" + strconv.FormatInt(time.Now().UnixNano(), 36) + "." +
		hex.EncodeToString(random) + "@" + domain + ">"
}

/*
 * How long sending may take.
 *
 * Without a limit, a server that accepts the connection and then says nothing
 * holds the tool call forever. dialTimeout bounds reaching the server;
 * sessionTimeout bounds the whole conversation after that, the message
 * included. Variables rather than constants so the tests need not wait.
 */
var (
	dialTimeout    = 30 * time.Second
	sessionTimeout = 2 * time.Minute
)

/*
 * deliver talks to the submission server.
 *
 * STARTTLS is required, not attempted: if the server will not encrypt, the
 * alternative is sending somebody's password and their letter across the
 * network in plain text, and no message is worth that. On 465, which is TLS
 * from the first byte, it connects encrypted to begin with.
 */
func deliver(host string, port int, user, password, from string, to []string, message []byte, roots *x509.CertPool) error {
	address := net.JoinHostPort(host, strconv.Itoa(port))
	auth := smtp.PlainAuth("", user, password, host)

	conn, err := (&net.Dialer{Timeout: dialTimeout}).Dial("tcp", address)
	if err != nil {
		return fmt.Errorf("connecting to %s: %w", address, err)
	}

	// One deadline for the whole session. STARTTLS wraps this connection
	// rather than replacing it, so the deadline still holds once encrypted.
	if err := conn.SetDeadline(time.Now().Add(sessionTimeout)); err != nil {
		conn.Close()

		return fmt.Errorf("connecting to %s: %w", address, err)
	}

	if port == 465 {
		conn = tls.Client(conn, tlsFor(host, roots))
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()

		return fmt.Errorf("connecting to %s: %w", address, err)
	}

	defer client.Close()

	if port != 465 {
		ok, _ := client.Extension("STARTTLS")
		if !ok {
			return fmt.Errorf("%s will not encrypt the connection, so the password "+
				"and the message would cross the network in the clear", address)
		}

		if err := client.StartTLS(tlsFor(host, roots)); err != nil {
			return fmt.Errorf("encrypting the connection to %s: %w", address, err)
		}
	}

	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("signing in to %s as %s: %w", address, user, err)
	}

	if err := client.Mail(from); err != nil {
		return fmt.Errorf("sending from %s: %w", from, err)
	}

	for _, address := range to {
		if err := client.Rcpt(address); err != nil {
			return fmt.Errorf("sending to %s: %w", address, err)
		}
	}

	w, err := client.Data()
	if err != nil {
		return err
	}

	if _, err := w.Write(message); err != nil {
		return err
	}

	// The whole message is with the server now. What it answers is its own
	// refusal; no answer at all leaves open whether it went.
	if err := w.Close(); err != nil {
		var said *textproto.Error

		if errors.As(err, &said) {
			return err
		}

		return fmt.Errorf("%w (%v)", ErrUnconfirmed, err)
	}

	// Taken. How the goodbye goes changes nothing about that.
	_ = client.Quit()

	return nil
}

// ErrUnconfirmed is a message the server was given whole and never said
// whether it took: it may have been sent.
var ErrUnconfirmed = errors.New("the mail server did not confirm the message, so it may have been sent; " +
	"check before sending it again")
