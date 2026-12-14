package finder

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/vault"
)

// Brain is one brain found on this computer, and what is in it.
type Brain struct {
	Path    string    `json:"path"`
	ID      string    `json:"id"`
	Created time.Time `json:"created,omitzero"`

	// Name is what the assistant of this brain is called, and Owner whom
	// it knows as its person, from its settings (brain.conf) when they are
	// there in words: what a person recognises a brain by in a list.
	Name  string `json:"name,omitempty"`
	Owner string `json:"owner,omitempty"`

	// Copy is a folder package copies wrote: a copy until a person
	// chooses it.
	Copy bool `json:"copy,omitempty"`

	// Where it is: a temporary folder, the trash, a folder whose name says
	// it is a backup.
	Temporary bool `json:"temporary,omitempty"`
	Trash     bool `json:"trash,omitempty"`
	Backup    bool `json:"backup,omitempty"`

	// What is in it.
	Facts         int `json:"facts"`
	Lessons       int `json:"lessons"`
	Conversations int `json:"conversations"`
	Messages      int `json:"messages"`

	// LastChange is when its database or write-ahead file was last
	// written; Bytes is how large both are together.
	LastChange time.Time `json:"last_change,omitzero"`
	Bytes      int64     `json:"bytes"`

	/*
	 * Content is a fingerprint of what is in it, read without its key:
	 * every remembered thing and every message by number, time and size.
	 * Two folders with the same Content hold the same brain at the same
	 * moment, whatever their bytes; a copy that has been written to since
	 * has another.
	 */
	Content string `json:"content,omitempty"`

	// Meaning is a fingerprint of what it means (Meaning, meaning.go):
	// empty when its key is not on this computer.
	Meaning string `json:"meaning,omitempty"`

	// Trouble is why it could not be read, when it could not.
	Trouble string `json:"trouble,omitempty"`
}

// Empty reports whether nothing has been learned or said in it.
func (b Brain) Empty() bool { return b.Facts == 0 && b.Lessons == 0 && b.Messages == 0 }

// Ordinary reports whether the brain may be opened without a person
// choosing it: not a copy, not temporary, not thrown away, readable.
func (b Brain) Ordinary() bool {
	return !b.Copy && !b.Temporary && !b.Trash && b.Trouble == ""
}

// Keys finds a brain's key on this computer, or nil.
type Keys func(dir string) *vault.Key

/*
 * Inspect reads what a brain is and what is in it, without changing a
 * byte of it (store.OpenToLook). A brain that cannot be read is still
 * returned, with Trouble saying why: a broken marker beside a database is
 * a brain somebody may be missing.
 */
func Inspect(dir string, keys Keys) Brain {
	b := Brain{
		Path:      dir,
		Temporary: Temporary(dir),
		Trash:     InTrash(dir),
		Backup:    LooksLikeABackup(dir),
	}

	if _, err := os.Stat(filepath.Join(dir, CopyMarker)); err == nil {
		b.Copy = true
	}

	raw, err := readSmall(filepath.Join(dir, Marker))
	if err == nil {
		var m BrainMark

		if m, err = ParseMarker(raw); err == nil {
			b.ID, b.Created = m.ID, m.Created
		}
	}

	if err != nil && !b.Copy {
		b.Trouble = "marker: " + err.Error()
	}

	if b.Copy && b.ID == "" {
		b.ID = copyBrainID(dir)
	}

	b.Name, b.Owner = namesIn(dir)

	db := filepath.Join(dir, Database)

	for _, f := range []string{db, db + "-wal"} {
		if info, err := os.Stat(f); err == nil {
			b.Bytes += info.Size()

			if info.ModTime().After(b.LastChange) {
				b.LastChange = info.ModTime()
			}
		}
	}

	if _, err := os.Stat(db); err != nil {
		// A marker and no database: a brain made and never opened.
		return b
	}

	var key *vault.Key
	if keys != nil {
		key = keys(dir)
	}

	/*
	 * A brain written while it is looked at may be read half old and half
	 * new (review 2.6): looked at again, up to three times, until nothing
	 * changed during the look.
	 */
	for try := 0; ; try++ {
		before := filesOf(db)
		looked := b

		// A private copy was already taken again while the brain changed
		// (store.OpenToLook): looked at once, never copied over and over
		// (review 3.3). Only a brain read in place is looked at again.
		copied, ok := lookInto(&looked, db, key)
		if !ok || copied || try == 2 {
			return looked
		}

		lookedAt(dir)

		if filesOf(db) == before {
			return looked
		}
	}
}

// lookedAt is called after each look into a brain, for tests.
var lookedAt = func(string) {}

// filesOf is the size and time of a brain's database and write-ahead file.
func filesOf(db string) (state [4]int64) {
	for i, f := range []string{db, db + "-wal"} {
		if info, err := os.Stat(f); err == nil {
			state[2*i], state[2*i+1] = info.Size(), info.ModTime().UnixNano()
		}
	}

	return state
}

// lookInto reads what is in a brain into b: whether it was read from a
// private copy, and false when it cannot be read (Trouble says why).
func lookInto(b *Brain, db string, key *vault.Key) (copied, ok bool) {
	look, err := store.OpenToLook(db, key)
	if err != nil {
		b.Trouble = "database: " + err.Error()

		return false, false
	}
	defer look.Close()

	sqldb := look.SQL()

	b.Facts = count(sqldb, `SELECT COUNT(*) FROM knowledge_facts WHERE retired_at IS NULL AND superseded_by IS NULL`)
	if b.Facts < 0 {
		b.Facts = count(sqldb, `SELECT COUNT(*) FROM knowledge_facts`)
	}

	b.Lessons = count(sqldb, `SELECT COUNT(*) FROM lessons`)
	b.Conversations = count(sqldb, `SELECT COUNT(*) FROM conversations`)
	b.Messages = count(sqldb, `SELECT COUNT(*) FROM messages`)

	for _, n := range []*int{&b.Facts, &b.Lessons, &b.Conversations, &b.Messages} {
		if *n < 0 {
			*n = 0
		}
	}

	b.Content = contentPrint(sqldb)

	if key != nil {
		if m, err := ReadMeaning(look); err == nil {
			b.Meaning = m.Print()
		}
	}

	return look.Copied(), true
}

// count is one number, or -1 when the table is not there (an older brain).
func count(db *sql.DB, query string) int {
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		return -1
	}

	return n
}

/*
 * contentPrint hashes, for every remembered thing, lesson and message,
 * its number, when it was made and how long its stored text is. Sealed
 * text is the same length whoever reads it, so this needs no key, and it
 * changes with every row added, taken away or rewritten.
 */
func contentPrint(db *sql.DB) string {
	h := sha256.New()

	for _, q := range []string{
		`SELECT id, created_at || ' ' || COALESCE(updated_at, ''), length(content) FROM knowledge_facts ORDER BY id`,
		`SELECT id, created_at || ' ' || COALESCE(updated_at, '') || ' ' || status, length(content) FROM lessons ORDER BY id`,
		`SELECT id, created_at, length(content) FROM messages ORDER BY id`,
	} {
		fmt.Fprintf(h, "%s\n", q)

		rows, err := db.Query(q)
		if err != nil {
			continue
		}

		for rows.Next() {
			var (
				id   int64
				at   sql.NullString
				size sql.NullInt64
			)

			if rows.Scan(&id, &at, &size) == nil {
				fmt.Fprintf(h, "%d\t%s\t%d\n", id, at.String, size.Int64)
			}
		}

		rows.Close()
	}

	return hex.EncodeToString(h.Sum(nil))[:32]
}

func readSmall(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	return io.ReadAll(io.LimitReader(f, MostMarkerBytes+1))
}

// copyBrainID is the brain a copy was made from, by its own marker.
func copyBrainID(dir string) string {
	raw, err := readSmall(filepath.Join(dir, CopyMarker))
	if err != nil {
		return ""
	}

	fields, err := object(raw)
	if err != nil {
		return ""
	}

	id, _ := fields["brain_id"].(string)
	if checkID(id) != nil {
		return ""
	}

	return id
}

// namesIn reads the assistant's name and its person's from a brain's
// settings: two lines of a small file, never a sealed value.
func namesIn(dir string) (name, owner string) {
	raw, err := readSmall(filepath.Join(dir, "brain.conf"))
	if err != nil {
		return "", ""
	}

	for _, line := range strings.Split(string(raw), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}

		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if v == "" || vault.IsSealedString(v) || len(v) > 120 {
			continue
		}

		switch k {
		case "BRAIN_NAME":
			name = v
		case "BRAIN_OWNER":
			owner = v
		}
	}

	return name, owner
}
