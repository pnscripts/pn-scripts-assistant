package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"

	"pn-scripts-assistant/internal/brain/vault"
)

// journaled opens a sealed brain at dir with a journal beside it (in
// another folder: the journal is never on the brain's drive).
func journaled(t *testing.T, dir string, key *vault.Key) (*DB, *Journal) {
	t.Helper()

	db, err := OpenSealed(filepath.Join(dir, "brain.sqlite"), key)
	if err != nil {
		t.Fatal(err)
	}

	j, err := OpenJournal(filepath.Join(dir+"-journal", "brain.journal"))
	if err != nil {
		t.Fatal(err)
	}

	db.UseJournal(j)

	t.Cleanup(func() { j.Close(); db.Close() })

	return db, j
}

// said is every message of the brain as "conversation title: role: text",
// sorted: what a person would see, read by meaning, not by number.
func said(t *testing.T, db *DB) []string {
	t.Helper()

	rows, err := db.SQL().Query(`SELECT c.title, m.role, m.content FROM messages m JOIN conversations c ON c.id = m.conversation_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var out []string

	for rows.Next() {
		var title, role, text string
		if err := rows.Scan(&title, &role, &text); err != nil {
			t.Fatal(err)
		}

		out = append(out, title+": "+role+": "+text)
	}

	sort.Strings(out)

	return out
}

func mustKey(t *testing.T) *vault.Key {
	k, err := vault.Generate()
	if err != nil {
		t.Fatal(err)
	}

	return k
}

func TestEverythingSaidGoesToTheJournalFirstAndIsLetGoOnceKept(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	db, j := journaled(t, dir, mustKey(t))

	conv, err := db.NewConversation("Dentist")
	if err != nil || conv <= 0 {
		t.Fatalf("%d %v", conv, err)
	}

	db.AddMessage(conv, "user", "", "", "When is the dentist?")
	db.AddMessage(conv, "assistant", "", "", "On Tuesday at 10.")

	entries, _ := j.Entries()
	if len(entries) != 6 {
		t.Fatalf("%d journal entries, want 3 and their numbers", len(entries))
	}

	// The journal holds the text sealed as the brain does.
	raw, _ := os.ReadFile(j.Path())
	if strings.Contains(string(raw), "dentist") || strings.Contains(string(raw), "Tuesday") {
		t.Error("the journal holds the words in the clear")
	}

	if kept, err := db.Settle(); err != nil || kept != 0 {
		t.Fatalf("settle: %d kept, %v", kept, err)
	}

	if entries, _ := j.Entries(); len(entries) != 0 {
		t.Errorf("after settling, %d entries are kept", len(entries))
	}

	if got := said(t, db); len(got) != 2 {
		t.Errorf("the brain holds %q", got)
	}
}

var errIO = errors.New("input/output error")

/*
 * The drive fails every write (it was pulled out): the conversation goes
 * on, from a conversation begun after it left; when it is back, every
 * word is in the brain once.
 */
func TestAConversationGoesOnWhileTheBrainCannotBeWritten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	db, j := journaled(t, dir, mustKey(t))

	before, _ := db.NewConversation("Before")
	db.AddMessage(before, "user", "", "", "Remember the milk.")

	away := true
	j.Fault(func(step string) error {
		if away && step == "brain-write" {
			return errIO
		}

		return nil
	})

	if _, err := db.AddMessage(before, "assistant", "", "", "I will."); err != nil {
		t.Fatalf("a message while the drive is away: %v", err)
	}

	during, err := db.NewConversation("During")
	if err != nil || during >= 0 {
		t.Fatalf("a conversation while the drive is away: %d %v", during, err)
	}

	for _, m := range []string{"Is the drive back?", "Not yet, I keep everything here."} {
		if _, err := db.AddMessage(during, "user", "", "", m); err != nil {
			t.Fatal(err)
		}
	}

	if s := db.Journaled(); s.NotWritten != 3 {
		t.Errorf("not written: %+v", s)
	}

	// Back.
	away = false

	rep, err := db.Replay()
	if err != nil {
		t.Fatal(err)
	}

	if rep.Conversations != 1 || rep.Messages != 3 {
		t.Errorf("replayed %+v", rep)
	}

	// The conversation begun while away has its own number now; a word
	// said in it after goes to that one.
	db.AddMessage(during, "assistant", "", "", "It is back.")

	want := []string{
		"Before: assistant: I will.", "Before: user: Remember the milk.",
		"During: assistant: It is back.", "During: user: Is the drive back?", "During: user: Not yet, I keep everything here.",
	}

	if got := said(t, db); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the brain holds\n%q\nwant\n%q", got, want)
	}

	// Twice is the same as once.
	if rep, _ := db.Replay(); rep.Wrote() {
		t.Errorf("a second replay wrote %+v", rep)
	}

	if kept, err := db.Settle(); err != nil || kept != 0 {
		t.Errorf("settle: %d, %v", kept, err)
	}
}

/*
 * The drive pulled out and the database "succeeding" into a file that is
 * no longer on it (measured on 20.11.2026): the brain that comes back has
 * none of it, and the journal puts it there once.
 */
func TestWritesIntoADriveThatLeftAreNotLost(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "drive", "brain")
	key := mustKey(t)
	db, _ := journaled(t, dir, key)

	conv, _ := db.NewConversation("Trip")
	db.AddMessage(conv, "user", "", "", "Book the train.")

	if _, err := db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}

	// The drive as it was when it left: a copy. Then it leaves (the
	// folder goes; the open file stays open, on nothing).
	kept := filepath.Join(root, "kept")
	copyDir(t, dir, kept)

	if err := os.Rename(dir, filepath.Join(root, "gone")); err != nil {
		t.Fatal(err)
	}

	for _, m := range []string{"And a hotel.", "Done, both."} {
		if _, err := db.AddMessage(conv, "user", "", "", m); err != nil {
			t.Fatal(err)
		}
	}

	// Back, as it was when it left.
	os.RemoveAll(filepath.Join(root, "gone"))

	if err := os.Rename(kept, dir); err != nil {
		t.Fatal(err)
	}

	if err := db.Reopen(); err != nil {
		t.Fatal(err)
	}

	if got := said(t, db); len(got) != 1 {
		t.Fatalf("the test needs the brain back without the words said while it was away: %q", got)
	}

	if _, err := db.Replay(); err != nil {
		t.Fatal(err)
	}

	want := []string{"Trip: user: And a hotel.", "Trip: user: Book the train.", "Trip: user: Done, both."}
	if got := said(t, db); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("after the drive came back: %q", got)
	}
}

// A number taken meanwhile by something else is never written over.
func TestAReplayNeverWritesOverWhatIsThere(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	db, j := journaled(t, dir, mustKey(t))

	conv, _ := db.NewConversation("A")
	id, _ := db.AddMessage(conv, "user", "", "", "first")

	// The message is lost from the brain, and its number given to another.
	db.SQL().Exec(`DELETE FROM messages WHERE id = ?`, id)
	db.UseJournal(nil)
	other, _ := db.AddMessage(conv, "user", "", "", "someone else's")
	db.SQL().Exec(`UPDATE messages SET id = ? WHERE id = ?`, id, other)
	db.UseJournal(j)

	rep, err := db.Replay()
	if err != nil {
		t.Fatal(err)
	}

	if rep.Messages != 1 || rep.Renumbered != 1 {
		t.Errorf("replay %+v", rep)
	}

	want := []string{"A: user: first", "A: user: someone else's"}
	if got := said(t, db); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%q", got)
	}
}

// The journal that cannot be written (a full disk, no permission): the
// brain is still written, and the failure is said.
func TestAJournalThatCannotBeWrittenStopsNothing(t *testing.T) {
	for _, fault := range []error{syscall.ENOSPC, syscall.EPERM, syscall.EIO} {
		dir := filepath.Join(t.TempDir(), "brain")
		db, j := journaled(t, dir, mustKey(t))

		j.Fault(func(step string) error {
			if strings.HasPrefix(step, "journal") {
				return fault
			}

			return nil
		})

		conv, err := db.NewConversation("x")
		if err != nil {
			t.Fatal(err)
		}

		if _, err := db.AddMessage(conv, "user", "", "", "hello"); err != nil {
			t.Errorf("%v: %v", fault, err)
		}

		if s := db.Journaled(); s.Failed == "" {
			t.Errorf("%v: the journal's failure is not said", fault)
		}

		if got := said(t, db); len(got) != 1 {
			t.Errorf("%v: %q", fault, got)
		}

		// Both failing is an error: nothing keeps the words.
		j.Fault(func(string) error { return fault })

		if _, err := db.AddMessage(conv, "user", "", "", "lost?"); err == nil {
			t.Errorf("%v: neither the brain nor the journal kept a message and nothing said so", fault)
		}
	}
}

func TestATornLastLineIsLeftOutAndADamagedJournalIsSaid(t *testing.T) {
	good := `{"k":"0123456789abcdef0123456789abcdef","kind":"conversation","text":"t","at":"2026-12-14T10:00:00Z"}` + "\n"

	entries, skipped, err := ParseJournal([]byte(good + `{"k":"0123456789ab`))
	if err != nil || len(entries) != 1 || skipped != 1 {
		t.Errorf("torn: %d %d %v", len(entries), skipped, err)
	}

	// Review 5: a damaged line in the middle is left out and counted; what
	// follows it is still read.
	if entries, skipped, err := ParseJournal([]byte("garbage\n" + good)); err != nil || len(entries) != 1 || skipped != 1 {
		t.Errorf("a damaged line in the middle: %d entries, %d skipped, %v", len(entries), skipped, err)
	}

	for _, bad := range []string{
		`{"k":"short","kind":"conversation"}`,
		`{"k":"0123456789abcdef0123456789abcdef","kind":"message","role":"user"}`,
		`{"k":"0123456789abcdef0123456789abcdef","kind":"id","id":-4}`,
		`{"k":"0123456789abcdef0123456789abcdef","kind":"delete"}`,
		`{"k":"0123456789abcdef0123456789abcdef","kind":"conversation","extra":1}`,
		`{"k":"0123456789abcdef0123456789abcdef","kind":"conversation","at":"yesterday"}`,
	} {
		if entries, skipped, _ := ParseJournal([]byte(bad + "\n")); len(entries) != 0 || skipped != 1 {
			t.Errorf("read as an entry: %s", bad)
		}
	}
}

func FuzzParseJournal(f *testing.F) {
	f.Add([]byte(`{"k":"0123456789abcdef0123456789abcdef","kind":"message","conv":3,"role":"user","text":"hi","at":"2026-12-14T10:00:00Z"}` + "\n"))
	f.Add([]byte("{\n"))
	f.Add([]byte(""))

	f.Fuzz(func(t *testing.T, raw []byte) {
		entries, _, err := ParseJournal(raw)
		if err != nil {
			return
		}

		for _, e := range entries {
			if !validKey(e.Key) {
				t.Fatalf("an entry with key %q", e.Key)
			}

			if e.Kind == "message" && e.Role == "" {
				t.Fatalf("a message with no role")
			}
		}
	})
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()

	os.MkdirAll(to, 0o700)

	entries, _ := os.ReadDir(from)
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(from, e.Name()))
		if err != nil {
			t.Fatal(err)
		}

		os.WriteFile(filepath.Join(to, e.Name()), raw, 0o600)
	}
}

// A conversation number below zero from before a restart is refused (it
// could never be placed), and a message the journal cannot place does not
// stop the rest being written.
func TestAMessageThatCannotBePlacedStopsNothingElse(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	db, j := journaled(t, dir, mustKey(t))

	if _, err := db.AddMessage(-3, "user", "", "", "from before a restart"); err == nil {
		t.Error("a message of a conversation this run never began was taken")
	}

	conv, _ := db.NewConversation("Kept")
	db.AddMessage(conv, "user", "", "", "kept")

	// An entry of a conversation the journal does not have, as a damaged
	// or older journal might hold; then one that can be placed.
	j.add(JournalEntry{Key: newKey(), Kind: "message", Conversation: -9, ConversationKey: newKey(), Role: "user", Text: "orphan", At: "2026-12-14T10:00:00Z"}, true)
	j.add(JournalEntry{Key: newKey(), Kind: "message", Conversation: conv, Role: "user", Text: "placed", At: "2026-12-14T10:00:01Z"}, true)

	rep, err := db.Replay()
	if err != nil {
		t.Fatal(err)
	}

	if rep.Unplaced != 1 || rep.Messages != 1 {
		t.Errorf("replay %+v", rep)
	}

	if got := said(t, db); fmt.Sprint(got) != fmt.Sprint([]string{"Kept: user: kept", "Kept: user: placed"}) {
		t.Errorf("%q", got)
	}

	if kept, _ := db.Settle(); kept != 1 {
		t.Errorf("%d kept after settling, want the one that could not be placed", kept)
	}
}

// Review 3: what the person deleted is never brought back by a replay.
func TestADeletedConversationIsNotBroughtBack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	db, _ := journaled(t, dir, mustKey(t))

	gone, _ := db.NewConversation("Forget this")
	db.AddMessage(gone, "user", "", "", "something private")

	kept, _ := db.NewConversation("Keep")
	db.AddMessage(kept, "user", "", "", "a")
	db.AddMessage(kept, "assistant", "", "", "b")
	db.AddMessage(kept, "user", "", "", "c")
	db.AddMessage(kept, "assistant", "", "", "d")

	if err := db.DeleteConversation(gone); err != nil {
		t.Fatal(err)
	}

	// Undo the last exchange of the other.
	if n, err := db.ForgetLastExchange(kept); err != nil || n != 2 {
		t.Fatalf("undo: %d %v", n, err)
	}

	rep, err := db.Replay()
	if err != nil {
		t.Fatal(err)
	}

	if rep.Wrote() {
		t.Errorf("a replay brought back what was deleted: %+v", rep)
	}

	if got := said(t, db); fmt.Sprint(got) != fmt.Sprint([]string{"Keep: assistant: b", "Keep: user: a"}) {
		t.Errorf("%q", got)
	}

	if kept, _ := db.Settle(); kept != 0 {
		t.Errorf("%d kept after settling", kept)
	}
}

// Review 4: a message whose conversation was deleted since stops nothing.
func TestAMessageOfADeletedConversationStopsNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	db, j := journaled(t, dir, mustKey(t))

	c, _ := db.NewConversation("A")
	db.Settle()

	j.add(JournalEntry{Key: newKey(), Kind: "message", Conversation: c, Role: "user", Text: "lost", At: "2026-12-14T10:00:00Z"}, true)
	db.UseJournal(nil)
	db.SQL().Exec(`DELETE FROM conversations WHERE id = ?`, c)
	db.UseJournal(j)

	other, _ := db.NewConversation("B")
	j.add(JournalEntry{Key: newKey(), Kind: "message", Conversation: other, Role: "user", Text: "placed", At: "2026-12-14T10:00:01Z"}, true)

	rep, err := db.Replay()
	if err != nil {
		t.Fatalf("one entry stopped the replay: %v", err)
	}

	if rep.Unplaced != 1 || rep.Messages != 1 {
		t.Errorf("%+v", rep)
	}
}

// Review 5: a write cut short is cut off again, so the next line is whole.
func TestALineCutShortDoesNotSpoilTheNext(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	db, j := journaled(t, dir, mustKey(t))

	c, _ := db.NewConversation("A")

	// A disk that took half a line and then failed.
	f, _ := os.OpenFile(j.Path(), os.O_APPEND|os.O_WRONLY, 0o600)
	before, _ := f.Stat()
	f.WriteString(`{"k":"0123456789abcdef0123`)
	f.Close()

	j.Fault(func(step string) error {
		if step == "journal-write" {
			return syscall.ENOSPC
		}

		return nil
	})
	db.AddMessage(c, "user", "", "", "while full")
	j.Fault(nil)

	// The half line was there before this write; this write's own part is
	// cut off, and the half line left as the damaged one it is.
	if info, _ := os.Stat(j.Path()); info.Size() < before.Size() {
		t.Fatalf("the journal lost what it held: %d < %d", info.Size(), before.Size())
	}

	db.AddMessage(c, "user", "", "", "after")

	if _, err := db.Replay(); err != nil {
		t.Fatalf("replay: %v", err)
	}

	if kept, err := db.Settle(); err != nil || kept != 0 {
		t.Errorf("settle: %d %v", kept, err)
	}
}

/*
 * Review 2.3: a power cut leaves the journal's last line cut short, and
 * the clean-up at start does not run (the brain could not be written).
 * Opening the journal again cuts it back to its last whole line, so the
 * next entry is not glued onto the cut one and lost with it.
 */
func TestAJournalOpenedAfterAPowerCutDoesNotGlueOntoTheCutLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j", "brain.journal")

	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := j.add(JournalEntry{Key: newKey(), Kind: "conversation", Text: "A", At: "2026-12-14T00:00:00Z"}, true); err != nil {
		t.Fatal(err)
	}

	j.Close()

	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"k":"0123456789abcdef0123`)
	f.Close()

	j, err = OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}

	defer j.Close()

	if err := j.add(JournalEntry{Key: newKey(), Kind: "conversation", Text: "B", At: "2026-12-14T00:00:01Z"}, true); err != nil {
		t.Fatal(err)
	}

	got, err := j.Entries()
	if err != nil || len(got) != 2 || got[1].Text != "B" {
		t.Fatalf("after the cut line: %+v %v, want A and B", got, err)
	}
}

/*
 * Review 2.5: a message the brain never took (it is only in the journal)
 * of a conversation the person deletes goes with it: the next settling
 * leaves nothing of it on the disk, not even sealed.
 */
func TestADeletedConversationLeavesNothingInTheJournal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	db, j := journaled(t, dir, mustKey(t))

	c, _ := db.NewConversation("A")
	db.Settle()

	j.add(JournalEntry{Key: newKey(), Kind: "message", Conversation: c, Role: "user", Text: "only in the journal", At: "2026-12-14T10:00:00Z"}, true)

	if err := db.DeleteConversation(c); err != nil {
		t.Fatal(err)
	}

	if kept, err := db.Settle(); err != nil || kept != 0 {
		t.Errorf("settle: %d kept, %v", kept, err)
	}

	raw, _ := os.ReadFile(j.Path())
	if strings.Contains(string(raw), `"kind":"message"`) {
		t.Errorf("the deleted conversation's message is still in the journal:\n%s", raw)
	}
}

/*
 * Review 2.7: the drive leaves and comes back between two looks of the
 * drive check (4 s), so the brain is never opened again. The file at its
 * place is then another than the one open: settling against the open one
 * would let go of words the file at its place does not hold. Settling
 * waits for the brain to be opened again, and the words come back.
 */
func TestADriveBackBeforeItWasMissedIsNotSettledAgainstTheOldFile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "drive", "brain")
	db, j := journaled(t, dir, mustKey(t))

	conv, _ := db.NewConversation("Trip")
	db.AddMessage(conv, "user", "", "", "Book the train.")
	db.Settle()

	if _, err := db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}

	kept := filepath.Join(root, "kept")
	copyDir(t, dir, kept)

	if err := os.Rename(dir, filepath.Join(root, "gone")); err != nil {
		t.Fatal(err)
	}

	db.AddMessage(conv, "user", "", "", "And a hotel.")

	os.RemoveAll(filepath.Join(root, "gone"))

	if err := os.Rename(kept, dir); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Settle(); err == nil {
		t.Error("settled against a file that is no longer at the brain's place")
	}

	if n, _, _ := ParseJournalFile(j.Path()); n == 0 {
		t.Fatal("the journal let go of a word the brain at its place does not hold")
	}

	if err := db.Reopen(); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Replay(); err != nil {
		t.Fatal(err)
	}

	want := []string{"Trip: user: And a hotel.", "Trip: user: Book the train."}
	if got := said(t, db); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("after the drive came back: %q", got)
	}

	if kept, err := db.Settle(); err != nil || kept != 0 {
		t.Errorf("settling after reopening: %d %v", kept, err)
	}
}

/*
 * Review 5.1: a spare stick cloned from the brain's drive (same id, same
 * place, same bytes up to the day it was made) put in while the drive is
 * out was opened as the brain, and the journal written into it. What the
 * brain was seen to hold on its drive (the newest line Settle found there
 * after a flush) must be in the file at the place before it is opened
 * again; a file without it is not this brain as it was left, and is not
 * opened. The same drive back, or one holding everything, is.
 */
func TestAnOlderCloneIsNotOpenedAsTheBrain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	db, _ := journaled(t, dir, mustKey(t))
	file := filepath.Join(dir, "brain.sqlite")

	conv, _ := db.NewConversation("Before the spare")
	db.AddMessage(conv, "user", "", "", "first")

	if _, err := db.Settle(); err != nil {
		t.Fatal(err)
	}

	// The spare is made now.
	spare := copyBrainFile(t, file)

	db.AddMessage(conv, "user", "", "", "said after the spare was made")

	if _, err := db.Settle(); err != nil {
		t.Fatal(err)
	}

	whole := copyBrainFile(t, file)

	// The drive leaves; the spare comes at its place.
	os.Rename(file, file+".left")
	os.Remove(file + "-wal")
	os.Remove(file + "-shm")
	putBrainFile(t, spare, file)

	if err := db.Reopen(); !errors.Is(err, ErrNotAsLeft) {
		t.Fatalf("the spare was opened: %v", err)
	}

	if !db.Replaced() {
		t.Error("refusing the spare made it count as the file open")
	}

	// The drive itself comes back.
	os.Remove(file)
	putBrainFile(t, whole, file)

	if err := db.Reopen(); err != nil {
		t.Fatalf("the brain's own drive was not opened again: %v", err)
	}

	if got := said(t, db); len(got) != 2 {
		t.Errorf("the brain holds %q", got)
	}
}

func copyBrainFile(t *testing.T, file string) []byte {
	t.Helper()

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

func putBrainFile(t *testing.T, raw []byte, file string) {
	t.Helper()

	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
