package store

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"pn-scripts-assistant/internal/account"
)

/*
 * The journal: what is said is on this computer before it is in the brain.
 *
 * The brain may live on a drive, and a drive can be pulled out in the
 * middle of a conversation. What happened then (measured): the database
 * connection went on "succeeding" into a file that was no longer on any
 * disk, or failed every write with an input/output error, and either way
 * the conversation since the drive left was gone once it came back.
 *
 * So every conversation begun and every message said is first appended to
 * a journal in this computer's own folder for the program (never on the
 * brain's drive) and flushed to the disk, then written to the brain under
 * the same random key. A message whose write to the brain fails is not an
 * error for the conversation: it is in the journal, and the conversation
 * goes on. When the brain can be written again (the drive is back, the
 * program starts after being killed), Replay writes whatever the journal
 * has and the brain does not, once, by its key; never over something that
 * is there. Settle then lets go of what the brain is known to hold.
 *
 * The text in the journal is sealed exactly as it is in the brain (the
 * brain's key, from this computer's keyring), so the journal reveals no
 * more than the brain itself would on this disk.
 */

// JournalEntry is one line of the journal.
type JournalEntry struct {
	// Key is the random key the row carries in the brain.
	Key string `json:"k"`

	// Kind is "conversation", "message", or "id": the number a row was
	// given, written after it was (for a renumbered replay to keep it).
	Kind string `json:"kind"`

	ID int64 `json:"id,omitempty"`

	// Conversation is the conversation a message belongs to: its number,
	// and its key when it was begun while journaling.
	Conversation    int64  `json:"conv,omitempty"`
	ConversationKey string `json:"conv_key,omitempty"`

	Role     string `json:"role,omitempty"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`

	// Text is as it is stored in the brain: sealed when the brain is.
	Text string `json:"text,omitempty"`
	At   string `json:"at,omitempty"`
}

// Journal is the file the entries are appended to.
type Journal struct {
	mu   sync.Mutex
	path string
	f    *os.File

	// fault, for tests: asked before each step that touches the disk.
	fault func(step string) error
}

// MostJournalLine is as long as one line of a journal may be read.
const MostJournalLine = 4 << 20

/*
 * OpenJournal opens (or makes) the journal at path, its folder readable by
 * this account only.
 */
func OpenJournal(path string) (*Journal, error) {
	account.Guard(path)

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}

	if err := cutToTheLastWholeLine(path, f); err != nil {
		f.Close()

		return nil, err
	}

	return &Journal{path: path, f: f}, nil
}

/*
 * cutToTheLastWholeLine leaves out a last line a power cut or a kill cut
 * short: the next entry appended after it would be glued onto it, and the
 * joined line left out with the entry in it (review 2.3). Only the cut
 * line goes: it was never a whole entry, and ParseJournal left it out.
 */
func cutToTheLastWholeLine(path string, f *os.File) error {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return err
	}

	r, err := os.Open(path)
	if err != nil {
		return err
	}
	defer r.Close()

	last := make([]byte, 1)
	if _, err := r.ReadAt(last, info.Size()-1); err != nil {
		return err
	}

	if last[0] == '\n' {
		return nil
	}

	// Back from the end, a block at a time, to the last line end.
	buf := make([]byte, 64<<10)

	for end := info.Size(); end > 0; {
		start := end - int64(len(buf))
		if start < 0 {
			start = 0
		}

		n, err := r.ReadAt(buf[:end-start], start)
		if err != nil && n != int(end-start) {
			return err
		}

		if i := bytes.LastIndexByte(buf[:n], '\n'); i >= 0 {
			return f.Truncate(start + int64(i) + 1)
		}

		end = start
	}

	return f.Truncate(0)
}

// Path is where the journal is.
func (j *Journal) Path() string { return j.path }

// Close closes the journal's file.
func (j *Journal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()

	return j.f.Close()
}

// Fault sets the test's fault hook.
func (j *Journal) Fault(f func(step string) error) { j.fault = f }

func (j *Journal) step(name string) error {
	if j.fault != nil {
		return j.fault(name)
	}

	return nil
}

/*
 * add appends one entry and, when flush is set, waits for the disk to have
 * it. A line is written whole in one call; one cut short by a power cut is
 * the last line, and ParseJournal leaves it out.
 */
func (j *Journal) add(e JournalEntry, flush bool) error {
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}

	line = append(line, '\n')

	j.mu.Lock()
	defer j.mu.Unlock()

	if err := j.step("journal-write"); err != nil {
		return err
	}

	// Where the journal ended: a line written in part (a full disk, an
	// input/output error) is cut off again, so the next line does not
	// follow half of this one.
	var end int64 = -1
	if info, err := j.f.Stat(); err == nil {
		end = info.Size()
	}

	if n, err := j.f.Write(line); err != nil || n != len(line) {
		if end >= 0 {
			_ = j.f.Truncate(end)
		}

		if err == nil {
			err = errors.New("the journal took part of a line")
		}

		return err
	}

	if !flush {
		return nil
	}

	if err := j.step("journal-sync"); err != nil {
		return err
	}

	return j.f.Sync()
}

// Entries reads every entry in the journal.
func (j *Journal) Entries() ([]JournalEntry, error) {
	j.mu.Lock()
	defer j.mu.Unlock()

	raw, err := os.ReadFile(j.path)
	if err != nil {
		return nil, err
	}

	entries, _, err := ParseJournal(raw)

	return entries, err
}

/*
 * ParseJournal reads a journal. A last line with no line end was cut by a
 * power cut or a kill mid-write, and is left out; a line in the middle
 * that is not an entry is a damaged journal and is refused (skipped
 * counts the lines left out, so a damaged journal is said, not
 * swallowed).
 */
func ParseJournal(raw []byte) (entries []JournalEntry, skipped int, err error) {
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		cut := bytes.LastIndexByte(raw, '\n')
		raw = raw[:cut+1]
		skipped++
	}

	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 64<<10), MostJournalLine)

	n := 0

	for sc.Scan() {
		n++

		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}

		e, err := parseEntry(line)
		if err != nil {
			// A damaged line (a power cut in the middle of one, and more
			// written after it) is left out and counted, never a reason
			// to read nothing that follows.
			skipped++

			continue
		}

		entries = append(entries, e)
	}

	if err := sc.Err(); err != nil {
		return entries, skipped, fmt.Errorf("the journal: %w", err)
	}

	return entries, skipped, nil
}

func parseEntry(line []byte) (JournalEntry, error) {
	if !utf8.Valid(line) {
		return JournalEntry{}, errors.New("not text")
	}

	var e JournalEntry

	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&e); err != nil {
		return JournalEntry{}, err
	}

	if !validKey(e.Key) {
		return JournalEntry{}, errors.New("an entry with no key")
	}

	switch e.Kind {
	case "conversation":
	case "message":
		if e.Conversation == 0 && e.ConversationKey == "" {
			return JournalEntry{}, errors.New("a message of no conversation")
		}

		if e.ConversationKey != "" && !validKey(e.ConversationKey) {
			return JournalEntry{}, errors.New("a message of a conversation with no key")
		}

		if e.Role == "" || len(e.Role) > 32 {
			return JournalEntry{}, errors.New("a message with no role")
		}
	case "gone":
	case "id":
		if e.ID <= 0 {
			return JournalEntry{}, errors.New("a number that is not one")
		}
	default:
		return JournalEntry{}, fmt.Errorf("an entry of kind %q", e.Kind)
	}

	if e.At != "" {
		if _, err := time.Parse(time.RFC3339, e.At); err != nil {
			return JournalEntry{}, errors.New("a time that is not one")
		}
	}

	return e, nil
}

func validKey(k string) bool {
	if len(k) != 32 {
		return false
	}

	_, err := hex.DecodeString(k)

	return err == nil
}

func newKey() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}

	return hex.EncodeToString(b[:])
}

/*
 * UseJournal makes every conversation begun and every message said go to
 * the journal first. Nil turns it off.
 */
func (d *DB) UseJournal(j *Journal) {
	d.jmu.Lock()
	defer d.jmu.Unlock()

	d.journal = j
}

func (d *DB) theJournal() *Journal {
	d.jmu.Lock()
	defer d.jmu.Unlock()

	return d.journal
}

/*
 * Provisional is a conversation begun while the brain could not be
 * written: a number below zero, good until Replay gives it its own.
 */
type provisional struct {
	key  string
	real int64
}

// sealedText is the text as the brain stores it, as a string.
func (d *DB) sealedText(text string) string {
	v := d.seal(text)

	switch t := v.(type) {
	case storedText:
		return string(t)
	case string:
		return t
	}

	return text
}

// newConversationJournaled is NewConversation with the journal in use.
func (d *DB) newConversationJournaled(j *Journal, title string) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	key := newKey()
	title = truncate(title, 60)

	if err := j.add(JournalEntry{Key: key, Kind: "conversation", Text: d.sealedText(title), At: now}, true); err != nil {
		// The journal is this computer's own folder: failing to write it
		// is not a reason to lose the brain's write as well.
		d.journalFailed(err)

		return d.insertConversation(title, now, key)
	}

	id, err := d.insertConversation(title, now, key)
	if err != nil {
		d.jmu.Lock()
		d.nextProvisional--
		id = d.nextProvisional

		if d.provisional == nil {
			d.provisional = map[int64]*provisional{}
		}

		d.provisional[id] = &provisional{key: key}
		d.jmu.Unlock()

		return id, nil
	}

	_ = j.add(JournalEntry{Key: key, Kind: "id", ID: id}, false)

	return id, nil
}

func (d *DB) insertConversation(title, now, key string) (int64, error) {
	if err := d.writeFault("brain-write"); err != nil {
		return 0, err
	}

	res, err := d.sql().Exec(
		`INSERT INTO conversations (title, created_at, updated_at, journal_key) VALUES (?, ?, ?, ?)`,
		d.seal(title), now, now, nullify(key),
	)
	if err != nil {
		return 0, fmt.Errorf("starting conversation: %w", err)
	}

	return res.LastInsertId()
}

// addMessageJournaled is AddMessage with the journal in use. content is
// already redacted.
func (d *DB) addMessageJournaled(j *Journal, conversationID int64, role, provider, model, content string) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	key := newKey()

	conv, convKey := d.conversationFor(conversationID)

	if conv < 0 && convKey == "" {
		// A number below zero this run never gave: one from before a
		// restart, whose conversation has its own number now. Nothing
		// could ever place the message, so it is refused, not kept.
		return 0, fmt.Errorf("recording message: no conversation %d", conversationID)
	}

	e := JournalEntry{Key: key, Kind: "message", Conversation: conversationID, ConversationKey: convKey,
		Role: role, Provider: provider, Model: model, Text: d.sealedText(content), At: now}

	journaled := true

	if err := j.add(e, true); err != nil {
		d.journalFailed(err)

		journaled = false
	}

	if conv < 0 {
		// Begun while the brain could not be written, and still not given
		// its own number: the journal holds it until Replay.
		if journaled {
			d.notWritten.Add(1)

			return 0, nil
		}

		return 0, errors.New("recording message: the brain cannot be written and the journal on this computer cannot either")
	}

	id, err := d.insertMessage(conv, role, provider, model, content, now, key)
	if err != nil {
		if journaled {
			d.notWritten.Add(1)

			return 0, nil
		}

		return 0, err
	}

	if journaled {
		_ = j.add(JournalEntry{Key: key, Kind: "id", ID: id}, false)
	}

	return id, nil
}

func (d *DB) insertMessage(conv int64, role, provider, model, content, now, key string) (int64, error) {
	if err := d.writeFault("brain-write"); err != nil {
		return 0, err
	}

	res, err := d.sql().Exec(
		`INSERT INTO messages (conversation_id, role, provider, model, content, created_at, updated_at, journal_key)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		conv, role, nullify(provider), nullify(model), d.seal(content), now, now, nullify(key),
	)
	if err != nil {
		return 0, fmt.Errorf("recording message: %w", err)
	}

	d.sql().Exec(`UPDATE conversations SET updated_at = ? WHERE id = ?`, now, conv)

	return res.LastInsertId()
}

// conversationFor is the number to write a message under, and the key of
// a conversation begun while journaling.
func (d *DB) conversationFor(id int64) (int64, string) {
	if id >= 0 {
		return id, ""
	}

	d.jmu.Lock()
	defer d.jmu.Unlock()

	p, ok := d.provisional[id]
	if !ok {
		return id, ""
	}

	if p.real > 0 {
		return p.real, p.key
	}

	return id, p.key
}

func (d *DB) journalFailed(err error) {
	d.jmu.Lock()
	d.journalErr = err
	d.jmu.Unlock()
}

// JournalState is what the journal holds that the brain may not.
type JournalState struct {
	// NotWritten counts messages since the program started that went to
	// the journal only (the brain could not be written).
	NotWritten int64 `json:"not_written"`

	// Failed is the last time the journal itself could not be written.
	Failed string `json:"failed,omitempty"`
}

// Journaled says what the journal holds that the brain may not.
func (d *DB) Journaled() JournalState {
	d.jmu.Lock()
	defer d.jmu.Unlock()

	s := JournalState{NotWritten: d.notWritten.Load()}
	if d.journalErr != nil {
		s.Failed = d.journalErr.Error()
	}

	return s
}

// ReplayReport is what one replay did.
type ReplayReport struct {
	Conversations int `json:"conversations"`
	Messages      int `json:"messages"`

	// Renumbered is how many were written under another number than the
	// one they had, because that number was taken by something else.
	Renumbered int `json:"renumbered"`

	// Already is how many entries the brain held already.
	Already int `json:"already"`

	// Unplaced is how many messages belong to a conversation neither the
	// brain nor the journal has: kept in the journal, not written.
	Unplaced int `json:"unplaced"`
}

// Wrote reports whether the replay wrote anything.
func (r ReplayReport) Wrote() bool { return r.Conversations+r.Messages > 0 }

/*
 * Replay writes into the brain whatever the journal has and the brain
 * does not: each conversation and message once, by its key, in the order
 * they were said, under the number it had when that number is free and
 * under a new one when something else has it. Nothing in the brain is
 * written over.
 */
func (d *DB) Replay() (ReplayReport, error) {
	var rep ReplayReport

	j := d.theJournal()
	if j == nil {
		return rep, nil
	}

	entries, err := j.Entries()
	if err != nil {
		return rep, err
	}

	ids := map[string]int64{}
	gone := map[string]bool{}

	for _, e := range entries {
		switch e.Kind {
		case "id":
			ids[e.Key] = e.ID
		case "gone":
			gone[e.Key] = true
		}
	}

	convs := map[string]int64{}

	tx, err := d.sql().Begin()
	if err != nil {
		return rep, err
	}
	defer tx.Rollback()

	for _, e := range entries {
		// Deleted by the person since: never brought back.
		if gone[e.Key] || (e.ConversationKey != "" && gone[e.ConversationKey]) {
			continue
		}

		switch e.Kind {
		case "conversation":
			id, wrote, renumbered, err := replayConversation(tx, e, ids[e.Key], d.stored(e.Text))
			if err != nil {
				return rep, err
			}

			convs[e.Key] = id
			count(&rep, wrote, renumbered)

		case "message":
			conv := e.Conversation
			if e.ConversationKey != "" {
				if c, ok := convs[e.ConversationKey]; ok {
					conv = c
				} else if c := lookupKey(tx, "conversations", e.ConversationKey); c > 0 {
					conv = c
				}
			}

			if conv > 0 && !exists(tx, "conversations", conv) {
				conv = 0
			}

			if conv <= 0 {
				// Its conversation is nowhere: kept in the journal (Settle
				// keeps what the brain does not hold) and said, never
				// written under a conversation it was not said in, and
				// never a reason to leave the rest unwritten.
				rep.Unplaced++

				continue
			}

			wrote, renumbered, err := replayMessage(tx, e, conv, ids[e.Key], d.stored(e.Text))
			if err != nil {
				return rep, err
			}

			if wrote {
				rep.Messages++
			} else {
				rep.Already++
			}

			if renumbered {
				rep.Renumbered++
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return rep, err
	}

	// Conversations begun while the brain could not be written have their
	// own numbers now.
	d.jmu.Lock()
	for _, p := range d.provisional {
		if c, ok := convs[p.key]; ok {
			p.real = c
		}
	}
	d.jmu.Unlock()

	return rep, nil
}

// stored is a journal's text as a query argument: already sealed when
// the brain seals (and so passed as it is), plain when it does not.
func (d *DB) stored(text string) any {
	if d.key == nil {
		return text
	}

	return storedText(text)
}

func count(rep *ReplayReport, wrote, renumbered bool) {
	if wrote {
		rep.Conversations++
	} else {
		rep.Already++
	}

	if renumbered {
		rep.Renumbered++
	}
}

func lookupKey(tx *sql.Tx, table, key string) int64 {
	var id int64

	_ = tx.QueryRow(`SELECT id FROM `+table+` WHERE journal_key = ?`, key).Scan(&id)

	return id
}

func exists(tx *sql.Tx, table string, id int64) bool {
	var n int

	_ = tx.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE id = ?`, id).Scan(&n)

	return n > 0
}

func free(tx *sql.Tx, table string, id int64) bool {
	if id <= 0 {
		return false
	}

	var n int

	_ = tx.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE id = ?`, id).Scan(&n)

	return n == 0
}

func replayConversation(tx *sql.Tx, e JournalEntry, had int64, text any) (id int64, wrote, renumbered bool, err error) {
	if id := lookupKey(tx, "conversations", e.Key); id > 0 {
		return id, false, false, nil
	}

	if free(tx, "conversations", had) {
		_, err = tx.Exec(`INSERT INTO conversations (id, title, created_at, updated_at, journal_key) VALUES (?, ?, ?, ?, ?)`,
			had, text, e.At, e.At, e.Key)

		return had, true, false, err
	}

	res, err := tx.Exec(`INSERT INTO conversations (title, created_at, updated_at, journal_key) VALUES (?, ?, ?, ?)`,
		text, e.At, e.At, e.Key)
	if err != nil {
		return 0, false, false, err
	}

	id, err = res.LastInsertId()

	return id, true, had > 0, err
}

func replayMessage(tx *sql.Tx, e JournalEntry, conv, had int64, text any) (wrote, renumbered bool, err error) {
	if lookupKey(tx, "messages", e.Key) > 0 {
		return false, false, nil
	}

	if free(tx, "messages", had) {
		_, err = tx.Exec(`INSERT INTO messages (id, conversation_id, role, provider, model, content, created_at, updated_at, journal_key)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, had, conv, e.Role, nullify(e.Provider), nullify(e.Model), text, e.At, e.At, e.Key)

		return err == nil, false, err
	}

	_, err = tx.Exec(`INSERT INTO messages (conversation_id, role, provider, model, content, created_at, updated_at, journal_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, conv, e.Role, nullify(e.Provider), nullify(e.Model), text, e.At, e.At, e.Key)

	return err == nil, had > 0, err
}

/*
 * Settle lets go of what the brain is known to hold: the brain's newest
 * writes are folded into its file (a checkpoint, which flushes it to the
 * disk), every key of the journal is looked for in the brain, and the
 * journal is written again with only what was not found. Nothing is let
 * go of that the brain was not seen to hold after its own flush.
 */
func (d *DB) Settle() (kept int, err error) {
	j := d.theJournal()
	if j == nil {
		return 0, nil
	}

	// The database file must still be where the brain is: a connection
	// to a drive that left goes on answering from a file that is on no
	// disk, and what it says it holds is not held.
	same, err := d.stillTheFileOpened()
	if err != nil {
		return 0, fmt.Errorf("the brain's file is not there: %w", err)
	}

	// A drive that left and came back before it was missed: the open
	// file is the one that left, and what it holds is not what the file
	// at the brain's place holds. Settled once it is opened again.
	if !same {
		return 0, errors.New("the brain's file was replaced; settled once it is opened again")
	}

	var busy, logged, folded int
	if err := d.sql().QueryRow(`PRAGMA wal_checkpoint(FULL)`).Scan(&busy, &logged, &folded); err != nil {
		return 0, fmt.Errorf("flushing the brain: %w", err)
	}

	if busy != 0 {
		return 0, errors.New("the brain is busy; settled later")
	}

	have := func(table, key string) bool {
		var n int

		err := d.sql().QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE journal_key = ?`, key).Scan(&n)

		return err == nil && n > 0
	}

	// Under the journal's own lock from reading to writing, so a line
	// added meanwhile is not written over.
	j.mu.Lock()
	defer j.mu.Unlock()

	raw, err := os.ReadFile(j.path)
	if err != nil {
		return 0, err
	}

	entries, _, err := ParseJournal(raw)
	if err != nil {
		return 0, err
	}

	var left []JournalEntry

	gone := map[string]bool{}
	for _, e := range entries {
		if e.Kind == "gone" {
			gone[e.Key] = true
		}
	}

	var newest heldLine

	for _, e := range entries {
		if gone[e.Key] || (e.ConversationKey != "" && gone[e.ConversationKey]) {
			continue
		}

		switch e.Kind {
		case "conversation":
			if !have("conversations", e.Key) {
				left = append(left, e)
			} else {
				newest = heldLine{table: "conversations", key: e.Key}
			}
		case "message":
			if !have("messages", e.Key) {
				left = append(left, e)
			} else {
				newest = heldLine{table: "messages", key: e.Key}
			}
		}
	}

	// What the brain's file was seen to hold after the flush: a file put
	// at its place later must hold it too to be opened (Reopen).
	if newest.key != "" {
		d.held.Store(newest)

		// Something new reached the drive: the brain is one generation
		// further, confirmed once that too is flushed onto it.
		if gen, err := d.raiseGeneration(); err == nil {
			var busy2, logged2, folded2 int
			if err := d.sql().QueryRow(`PRAGMA wal_checkpoint(FULL)`).Scan(&busy2, &logged2, &folded2); err == nil && busy2 == 0 {
				d.confirmed.Store(gen)
			}
		}
	}

	// The numbers of what is left, so a replay keeps them.
	waiting := map[string]bool{}
	for _, e := range left {
		waiting[e.Key] = true
	}

	for _, e := range entries {
		if e.Kind == "id" && waiting[e.Key] {
			left = append(left, e)
		}
	}

	return len(waiting), j.rewriteLocked(left)
}

// rewriteLocked replaces the journal with these entries, whole or not at
// all. The journal's lock is held.
func (j *Journal) rewriteLocked(entries []JournalEntry) error {
	var b strings.Builder

	for _, e := range entries {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}

		b.Write(line)
		b.WriteByte('\n')
	}

	if err := j.step("journal-rewrite"); err != nil {
		return err
	}

	tmp := j.path + ".new"

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	if _, err := f.WriteString(b.String()); err != nil {
		f.Close()
		os.Remove(tmp)

		return err
	}

	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)

		return err
	}

	f.Close()

	if err := os.Rename(tmp, j.path); err != nil {
		os.Remove(tmp)

		return err
	}

	if dir, err := os.Open(filepath.Dir(j.path)); err == nil {
		_ = dir.Sync()
		dir.Close()
	}

	nf, err := os.OpenFile(j.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	j.f.Close()
	j.f = nf

	return nil
}

// writeFault is the test's fault for a write to the brain.
func (d *DB) writeFault(step string) error {
	if j := d.theJournal(); j != nil && j.fault != nil {
		return j.fault(step)
	}

	return nil
}

// ParseJournalFile counts what a journal file holds of conversations and
// messages, read without opening it for writing.
func ParseJournalFile(path string) (count, skipped int, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, err
	}

	entries, skipped, err := ParseJournal(raw)

	for _, e := range entries {
		if e.Kind != "id" {
			count++
		}
	}

	return count, skipped, err
}

/*
 * forgetInJournal records that the rows with these keys were deleted by
 * the person, so a replay never brings them back (and Settle lets go of
 * them). Best effort: the journal failing to take it is said, as any
 * failure of the journal is.
 */
func (d *DB) forgetInJournal(keys []string) {
	j := d.theJournal()
	if j == nil || len(keys) == 0 {
		return
	}

	for _, k := range keys {
		if !validKey(k) {
			continue
		}

		if err := j.add(JournalEntry{Key: k, Kind: "gone"}, false); err != nil {
			d.journalFailed(err)

			return
		}
	}

	if err := j.sync(); err != nil {
		d.journalFailed(err)
	}
}

func (j *Journal) sync() error {
	j.mu.Lock()
	defer j.mu.Unlock()

	return j.f.Sync()
}

// keysOf is the journal keys of the rows a query names.
/*
 * journalOnlyOf is the keys of the journal's messages of a conversation:
 * by its number, unless the message names its conversation by a key that
 * is another's (a conversation renumbered by a replay may carry a number
 * this one had).
 */
func (d *DB) journalOnlyOf(conversation int64, own []string) []string {
	j := d.theJournal()
	if j == nil {
		return nil
	}

	entries, err := j.Entries()
	if err != nil {
		return nil
	}

	var out []string

	for _, e := range entries {
		if e.Kind == "message" && e.Conversation == conversation && (e.ConversationKey == "" || slices.Contains(own, e.ConversationKey)) {
			out = append(out, e.Key)
		}
	}

	return out
}

func (d *DB) keysOf(query string, args ...any) []string {
	rows, err := d.sql().Query(query, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []string

	for rows.Next() {
		var k sql.NullString
		if rows.Scan(&k) == nil && k.Valid {
			out = append(out, k.String)
		}
	}

	return out
}
