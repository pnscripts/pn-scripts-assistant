package finder_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/store"
)

func brainWith(t *testing.T, dir string, facts ...string) string {
	t.Helper()

	path := filepath.Join(dir, "brain.sqlite")

	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, f := range facts {
		if _, err := db.AddFact("person", f, nil); err != nil {
			t.Fatal(err)
		}
	}

	db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)

	return path
}

/*
 * Review 10.2: a copy is behind the brain when the brain holds every
 * remembered thing, lesson and message it holds (a backup taken before
 * the brain went on); one holding something the brain does not (written
 * on elsewhere, whatever its count) has grown apart from it.
 */
func TestACopyIsBehindOnlyWhenTheBrainHoldsAllItHolds(t *testing.T) {
	// Copies as they are made: the file copied, then written on.
	copyOf := func(db string, facts ...string) string {
		raw, err := os.ReadFile(db)
		if err != nil {
			t.Fatal(err)
		}

		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "brain.sqlite"), raw, 0o600); err != nil {
			t.Fatal(err)
		}

		return brainWith(t, dir, facts...)
	}

	brain := brainWith(t, t.TempDir(), "the sea")
	less := copyOf(brain)
	apart := copyOf(brain, "a longer thing said elsewhere")
	brainWith(t, filepath.Dir(brain), "the hills")
	same := copyOf(brain)
	more := copyOf(brain, "the laptop's own")

	for name, c := range map[string]struct {
		copy string
		want bool
	}{
		"the same":             {same, true},
		"taken before":         {less, true},
		"written on further":   {more, false},
		"grown apart, as many": {apart, false},
	} {
		behind, err := finder.Behind(c.copy, brain)
		if err != nil || behind != c.want {
			t.Errorf("%s: behind %v %v, want %v", name, behind, err, c.want)
		}
	}

	if _, err := finder.Behind(filepath.Join(t.TempDir(), "none.sqlite"), brain); err == nil {
		t.Error("a database that is not there is said to be behind")
	}
}

/*
 * Review 11.1: the brain lets go of rows by itself (lessons tidied, a
 * message forgotten, a fact deleted or retired). A backup taken before
 * still holds them; it is behind all the same: only a row the brain never
 * had (a number past every one it gave out, or the same number made at
 * another time) or one changed later on the copy is written elsewhere.
 */
func TestABackupStaysBehindWhenTheBrainLetsGoOfThings(t *testing.T) {
	dir := t.TempDir()
	brain := brainWith(t, dir, "the sea", "the hills", "the last one")

	raw, _ := os.ReadFile(brain)
	backup := filepath.Join(t.TempDir(), "brain.sqlite")
	os.WriteFile(backup, raw, 0o600)

	db, err := store.Open(brain)
	if err != nil {
		t.Fatal(err)
	}

	// An older thing deleted (its number not given out again), another
	// retired, and the brain goes on.
	if err := db.DeleteFact(1); err != nil {
		t.Fatal(err)
	}

	soon := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	db.SQL().Exec(`UPDATE knowledge_facts SET retired_at = ?, updated_at = ? WHERE id = 2`, soon, soon)
	// A text rewritten in the brain (RewritePaths): longer, changed later.
	db.SQL().Exec(`UPDATE knowledge_facts SET content = content || ' rewritten', updated_at = ? WHERE id = 3`, soon)
	db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	db.Close()
	brainWith(t, dir, "said later")

	if behind, err := finder.Behind(backup, brain); err != nil || !behind {
		t.Errorf("a backup from before the brain let go of things: behind %v %v", behind, err)
	}

	// Changed later on the copy: written elsewhere.
	look, _ := store.Open(backup)
	look.SQL().Exec(`UPDATE knowledge_facts SET updated_at = '2099-01-01T00:00:00Z' WHERE id = 2`)
	look.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	look.Close()

	if behind, _ := finder.Behind(backup, brain); behind {
		t.Error("a copy changed later than the brain is said to be behind")
	}
}

/*
 * Review 12.1: the brain forgets its newest things after a copy was taken
 * (forget the last exchange); the copy, used on a laptop, gives out the
 * same numbers to what is said there. Those are written elsewhere: made
 * after anything the copy and the brain still share. A new conversation
 * on the copy is the same. Review 12.3: sealing the brain makes every
 * text another length without marking it changed; a backup from before
 * is behind all the same.
 */
func TestNumbersTheBrainForgotAndACopyGaveOutAgainAreWrittenElsewhere(t *testing.T) {
	dir := t.TempDir()
	brain := brainWith(t, dir, "the sea", "the hills")

	raw, _ := os.ReadFile(brain)
	laptop := filepath.Join(t.TempDir(), "brain.sqlite")
	os.WriteFile(laptop, raw, 0o600)

	brainWith(t, dir, "said at home, then forgotten")

	db, _ := store.Open(brain)
	db.DeleteFact(3)
	db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	db.Close()

	// A second later on the laptop: number 3 again.
	time.Sleep(1100 * time.Millisecond)
	brainWith(t, filepath.Dir(laptop), "said on the laptop")

	if behind, err := finder.Behind(laptop, brain); err != nil || behind {
		t.Errorf("a number forgotten at home and given out on the laptop: behind %v %v", behind, err)
	}

	// A conversation begun on a copy.
	talk := filepath.Join(t.TempDir(), "brain.sqlite")
	raw, _ = os.ReadFile(brain)
	os.WriteFile(talk, raw, 0o600)

	look, _ := store.Open(talk)
	look.SQL().Exec(`INSERT INTO conversations (title, created_at, updated_at) VALUES ('on the laptop', '2099-01-01T00:00:00Z', '2099-01-01T00:00:00Z')`)
	look.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	look.Close()

	if behind, _ := finder.Behind(talk, brain); behind {
		t.Error("a conversation begun on a copy is said to be behind")
	}

	// Sealed at home after the backup was taken: every text longer.
	backup := filepath.Join(t.TempDir(), "brain.sqlite")
	raw, _ = os.ReadFile(brain)
	os.WriteFile(backup, raw, 0o600)

	db, _ = store.Open(brain)
	db.SQL().Exec(`UPDATE knowledge_facts SET content = 'pnsealed1:' || hex(content) || 'xxxxxxxxxxxxxxxx'`)
	db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	db.Close()

	if behind, err := finder.Behind(backup, brain); err != nil || !behind {
		t.Errorf("a backup from before the brain was sealed: behind %v %v", behind, err)
	}
}

// Review 13.1: the brain let go of every row a backup holds in one table
// (all its lessons tidied, its facts deleted): what the other tables
// still share says when the backup was taken.
func TestABackupWhoseWholeTableTheBrainLetGoOfIsBehind(t *testing.T) {
	dir := t.TempDir()
	brain := brainWith(t, dir, "the sea", "the hills")

	db, _ := store.Open(brain)
	db.SQL().Exec(`INSERT INTO conversations (title, created_at, updated_at) VALUES ('kept', ?, ?)`,
		time.Now().UTC().Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339))
	db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	db.Close()

	raw, _ := os.ReadFile(brain)
	backup := filepath.Join(t.TempDir(), "brain.sqlite")
	os.WriteFile(backup, raw, 0o600)

	time.Sleep(1100 * time.Millisecond)

	db, _ = store.Open(brain)
	db.DeleteFact(1)
	db.DeleteFact(2)
	db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	db.Close()
	brainWith(t, dir, "said later")

	if behind, err := finder.Behind(backup, brain); err != nil || !behind {
		t.Errorf("a backup whose facts the brain all let go of: behind %v %v", behind, err)
	}
}

// Review 14.1: lessons the brain tidied away, newer than the newest lesson
// it still shares with a backup but older than the newest thing they
// share at all, were in the brain when the backup was taken.
func TestTheCopysNewestSharedRowOfAnyTableSaysWhenItWasTaken(t *testing.T) {
	dir := t.TempDir()
	brain := brainWith(t, dir)

	at := func(s int) string { return time.Date(2026, 12, 15, 9, 0, s, 0, time.UTC).Format(time.RFC3339) }

	db, _ := store.Open(brain)
	db.SQL().Exec(`INSERT INTO conversations (id, title, created_at, updated_at) VALUES (1, 't', ?, ?)`, at(0), at(0))
	for i, s := range []int{1, 2, 3} {
		db.SQL().Exec(`INSERT INTO lessons (id, content, created_at, updated_at, status) VALUES (?, 'a lesson', ?, ?, 'new')`, i+1, at(s), at(s))
	}
	if _, err := db.SQL().Exec(`INSERT INTO messages (id, conversation_id, role, content, created_at, updated_at) VALUES (1, 1, 'user', 'hello', ?, ?)`, at(9), at(9)); err != nil {
		t.Fatal(err)
	}
	db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	db.Close()

	raw, _ := os.ReadFile(brain)
	backup := filepath.Join(t.TempDir(), "brain.sqlite")
	os.WriteFile(backup, raw, 0o600)

	// Lessons 2 and 3 tidied away; lesson 1 still shared.
	db, _ = store.Open(brain)
	db.SQL().Exec(`DELETE FROM lessons WHERE id IN (2, 3)`)
	db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	db.Close()

	if behind, err := finder.Behind(backup, brain); err != nil || !behind {
		t.Errorf("lessons tidied away from before the backup: behind %v %v", behind, err)
	}
}
