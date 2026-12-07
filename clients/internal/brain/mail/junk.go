package mail

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

/*
 * Two things the Mail screen does to one message on the server: show all of
 * its headers, and move it to the spam folder.
 *
 * A message is named by its number in the folder, and that number moves
 * whenever a message before it is deleted, from this program or from any
 * other. So both are handed the message the screen showed (same), and both
 * read the message at that number first: a different message there is
 * refused, never shown as the one asked about and never moved. The move
 * itself is by the message's UID, which does not move.
 */

// ErrNotThatMessage is a number that now names another message.
var ErrNotThatMessage = errors.New("the message is no longer where it was; read the mail again")

// ErrNoJunkFolder is a mailbox with no folder for spam.
var ErrNoJunkFolder = errors.New("the mailbox has no folder for spam")

// ErrCannotMove is a server that cannot move one message by itself.
var ErrCannotMove = errors.New("the mail server cannot move a single message (it supports neither MOVE nor UIDPLUS)")

// Headers reads every header of one message, as it came. same is asked
// about the message found at that number; false refuses it.
func Headers(a Account, box string, number int, same func(Message) bool) (Message, string, error) {
	if !a.Configured() {
		return Message{}, "", errNotSetUp
	}

	if box == "" {
		box = "INBOX"
	}

	c, err := dial(a, 30*time.Second)
	if err != nil {
		return Message{}, "", err
	}

	defer c.close()

	if err := c.login(a.User, a.Password); err != nil {
		return Message{}, "", err
	}

	if _, err := c.examine(box); err != nil {
		return Message{}, "", err
	}

	lines, err := c.send("FETCH %d (BODY.PEEK[HEADER])", number)
	if err != nil {
		return Message{}, "", fmt.Errorf("reading message %d: %w", number, err)
	}

	lines = replyFor(lines, number)

	found := parseHeaders(lines)
	if len(found) == 0 {
		return Message{}, "", ErrNotThatMessage
	}

	msg := found[0]
	msg.Number = number

	if same != nil && !same(msg) {
		return Message{}, "", ErrNotThatMessage
	}

	raw := ""

	for _, line := range lines {
		if strings.Contains(line, "\n") && len(line) > len(raw) {
			raw = line
		}
	}

	return msg, strings.TrimRight(strings.ReplaceAll(raw, "\r\n", "\n"), "\n"), nil
}

// examine opens a folder to read only: nothing in it changes, not even
// what is marked as read.
func (c *client) examine(name string) (int, error) {
	lines, err := c.send("EXAMINE %s", quote(name))
	if err != nil {
		return 0, fmt.Errorf("opening %s: %w", name, err)
	}

	for _, line := range lines {
		if fields := strings.Fields(line); len(fields) >= 3 &&
			fields[0] == "*" && strings.EqualFold(fields[2], "EXISTS") {
			n, _ := strconv.Atoi(fields[1])

			return n, nil
		}
	}

	return 0, nil
}

/*
 * MoveToJunk moves one message from box to the mailbox's spam folder and
 * says which folder that was, and the message as it found it.
 *
 * The spam folder is the one the server marks \Junk (RFC 6154), else one
 * named as mail programs name it (Junk, Spam, Bulk Mail, …). A mailbox with
 * neither is not guessed at: ErrNoJunkFolder. The move is MOVE (RFC 6851);
 * a server without it copies, marks the one message deleted and expunges
 * that one message by UID (UIDPLUS). A server with neither is refused
 * rather than expunging every message somebody else marked deleted.
 */
func MoveToJunk(a Account, box string, number int, same func(Message) bool) (string, Message, error) {
	if !a.Configured() {
		return "", Message{}, errNotSetUp
	}

	if box == "" {
		box = "INBOX"
	}

	c, err := dial(a, 60*time.Second)
	if err != nil {
		return "", Message{}, err
	}

	defer c.close()

	if err := c.login(a.User, a.Password); err != nil {
		return "", Message{}, err
	}

	caps, err := c.capabilities()
	if err != nil {
		return "", Message{}, err
	}

	move, uidplus := caps["MOVE"], caps["UIDPLUS"]
	if !move && !uidplus {
		return "", Message{}, ErrCannotMove
	}

	listed, err := c.send(`LIST "" "*"`)
	if err != nil {
		return "", Message{}, fmt.Errorf("listing the folders: %w", err)
	}

	junk := junkFolder(listed, box)
	if junk == "" {
		return "", Message{}, ErrNoJunkFolder
	}

	if _, err := c.selectBox(box); err != nil {
		return "", Message{}, err
	}

	lines, err := c.send("FETCH %d (UID BODY.PEEK[HEADER.FIELDS (FROM REPLY-TO SUBJECT DATE MESSAGE-ID)])", number)
	if err != nil {
		return "", Message{}, fmt.Errorf("reading message %d: %w", number, err)
	}

	own := replyFor(lines, number)
	found := parseHeaders(own)
	uid := uidIn(own)

	if len(found) == 0 || uid == 0 {
		return "", Message{}, ErrNotThatMessage
	}

	found[0].Number = number

	if same != nil && !same(found[0]) {
		return "", Message{}, ErrNotThatMessage
	}

	if move {
		if _, err := c.send("UID MOVE %d %s", uid, quote(junk)); err != nil {
			return "", Message{}, fmt.Errorf("moving the message to %s: %w", junk, err)
		}

		return junk, found[0], nil
	}

	if _, err := c.send("UID COPY %d %s", uid, quote(junk)); err != nil {
		return "", Message{}, fmt.Errorf("copying the message to %s: %w", junk, err)
	}

	if _, err := c.send(`UID STORE %d +FLAGS.SILENT (\Deleted)`, uid); err != nil {
		return "", Message{}, fmt.Errorf("the message was copied to %s but could not be taken out of %s: %w", junk, box, err)
	}

	if _, err := c.send("UID EXPUNGE %d", uid); err != nil {
		return "", Message{}, fmt.Errorf("the message was copied to %s and marked deleted in %s: %w", junk, box, err)
	}

	return junk, found[0], nil
}

// capabilities is what the server says it can do, by name in capitals.
func (c *client) capabilities() (map[string]bool, error) {
	lines, err := c.send("CAPABILITY")
	if err != nil {
		return nil, fmt.Errorf("asking the server what it can do: %w", err)
	}

	out := map[string]bool{}

	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "*" || !strings.EqualFold(fields[1], "CAPABILITY") {
			continue
		}

		for _, f := range fields[2:] {
			out[strings.ToUpper(f)] = true
		}
	}

	return out, nil
}

/*
 * replyFor is the part of a FETCH reply about one message: from its own
 * "* <number> FETCH" line to the next untagged line. A server may send
 * other FETCH lines (flags of another message) in the same reply.
 */
func replyFor(lines []string, number int) []string {
	var out []string

	in := false

	for _, line := range lines {
		if strings.HasPrefix(line, "* ") && !strings.Contains(line, "\n") {
			fields := strings.Fields(line)
			in = len(fields) >= 3 && fields[1] == strconv.Itoa(number) && strings.EqualFold(fields[2], "FETCH")
		}

		if in {
			out = append(out, line)
		}
	}

	return out
}

var uidField = regexp.MustCompile(`(?i)\bUID (\d+)`)

// uidIn is the UID in one message's FETCH reply, read from the protocol's
// own lines (a header literal has line breaks in it and may say anything,
// "UID 5" too); 0 when there is none.
func uidIn(lines []string) int {
	for _, line := range lines {
		if strings.Contains(line, "\n") {
			continue
		}

		if m := uidField.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])

			return n
		}
	}

	return 0
}

var listLine = regexp.MustCompile(`^\* LIST \(([^)]*)\) (?:"(?:[^"\\]|\\.)*"|NIL) (.+)$`)

// junkNames are the spam folders mail programs make, by the last part of
// the name, lower case. (A name in another alphabet arrives in modified
// UTF-7 and is found by its \Junk mark instead.)
var junkNames = []string{"junk", "spam", "junk e-mail", "junk email", "bulk mail"}

// junkFolder picks the spam folder out of a LIST reply: marked \Junk first,
// then by name. Never the folder the message is in.
func junkFolder(lines []string, box string) string {
	type folder struct{ name, attrs string }

	var all []folder

	for _, line := range lines {
		m := listLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}

		name := strings.TrimSpace(m[2])

		if strings.HasPrefix(name, `"`) {
			unquoted, err := strconv.Unquote(name)
			if err != nil {
				continue
			}

			name = unquoted
		}

		if name == "" || strings.EqualFold(name, box) || strings.ContainsAny(name, "\r\n\x00{") {
			continue
		}

		all = append(all, folder{name, strings.ToLower(m[1])})
	}

	for _, f := range all {
		if strings.Contains(f.attrs, `\junk`) && !strings.Contains(f.attrs, `\noselect`) {
			return f.name
		}
	}

	for _, want := range junkNames {
		for _, f := range all {
			if strings.Contains(f.attrs, `\noselect`) {
				continue
			}

			last := strings.ToLower(f.name)
			if i := strings.LastIndexAny(last, "/."); i >= 0 {
				last = last[i+1:]
			}

			if last == want {
				return f.name
			}
		}
	}

	return ""
}
