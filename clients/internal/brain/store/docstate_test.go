package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

/*
 * The Documents screen (interface 2.0) says why a document holds nothing:
 * a scan, a password, a file that would not open. Migration 42 keeps that
 * reason beside the document.
 */

// The numbers of the last migrations are what a brain already ran: a merge
// that put another migration in front of them would run the wrong statement
// on every brain that has them (1.5.0 ran 40, the passage branch's test
// brains ran 41).
func TestTheMigrationsKeepTheirNumbers(t *testing.T) {
	if len(migrations) < 42 {
		t.Fatalf("%d migrations", len(migrations))
	}

	for number, wants := range map[int]string{
		40: "CREATE TABLE IF NOT EXISTS tool_use",
		41: "CREATE TABLE IF NOT EXISTS doc_index (",
		42: "ALTER TABLE doc_index ADD COLUMN reason",
		43: "ALTER TABLE deeds ADD COLUMN decided_on",
	} {
		if !strings.Contains(migrations[number-1], wants) {
			t.Errorf("migration %d is not %q", number, wants)
		}
	}
}

// A brain of 1.5.0 (40 migrations) gains the index and its reasons, and
// keeps its conversation.
func TestA150BrainGainsTheDocumentReasons(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	whole := migrations

	t.Cleanup(func() { migrations = whole })

	migrations = whole[:40]

	old, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	conv, _ := old.NewConversation("kept")
	if _, err := old.AddMessage(conv, "user", "", "", "the lease"); err != nil {
		t.Fatal(err)
	}

	old.Close()

	migrations = whole

	db, err := Open(path)
	if err != nil {
		t.Fatalf("upgrading a 1.5.0 brain: %v", err)
	}

	t.Cleanup(func() { db.Close() })

	if v := version(t, db); v != len(whole) {
		t.Errorf("schema version %d, want %d", v, len(whole))
	}

	if h, _ := db.History(conv); len(h) != 1 {
		t.Errorf("the conversation did not survive: %d", len(h))
	}

	if _, err := db.IndexDocumentWhy(0, "/docs/scan.pdf", 9, time.Now(), nil, ReasonNoText); err != nil {
		t.Fatal(err)
	}

	docs, _ := db.IndexedDocuments("bge-m3")
	if len(docs) != 1 || docs[0].Reason != ReasonNoText {
		t.Fatalf("%+v", docs)
	}
}

// A brain that already ran migration 41 (a test brain of the passage
// branch) keeps its documents and passages, and they read as fine.
func TestABrainWithThePassageIndexKeepsIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	whole := migrations

	t.Cleanup(func() { migrations = whole })

	migrations = whole[:41]

	old, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	// Written the way migration 41's code wrote it: no reason column yet.
	now := time.Now().UTC().Format(time.RFC3339Nano)

	res, err := old.sql().Exec(`INSERT INTO doc_index (path, size, modified, indexed_at) VALUES (?, ?, ?, ?)`,
		"/docs/наем.txt", 5, now, now)
	if err != nil {
		t.Fatal(err)
	}

	id, _ := res.LastInsertId()

	if _, err := old.sql().Exec(`INSERT INTO doc_passages (doc_id, n, page, first_line, last_line, text) VALUES (?, 1, 2, 1, 1, ?)`,
		id, "Наемът е 500."); err != nil {
		t.Fatal(err)
	}

	old.Close()

	migrations = whole

	db, err := Open(path)
	if err != nil {
		t.Fatalf("upgrading a brain with the passage index: %v", err)
	}

	t.Cleanup(func() { db.Close() })

	docs, _ := db.IndexedDocuments("bge-m3")
	if len(docs) != 1 || docs[0].Reason != "" || docs[0].Passages != 1 || docs[0].Pages != 2 {
		t.Fatalf("%+v", docs)
	}

	ps, err := db.DocumentPassages(docs[0].ID)
	if err != nil || len(ps) != 1 || ps[0].Text != "Наемът е 500." || ps[0].Page != 2 {
		t.Fatalf("%+v %v", ps, err)
	}
}

// A document read again loses the reason it had; one read with a reason
// keeps no passages from before.
func TestTheReasonFollowsTheLastReading(t *testing.T) {
	d := open(t)

	id, err := d.IndexDocumentWhy(0, "/docs/a.pdf", 1, time.Now(), nil, ReasonLocked)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := d.IndexDocumentWhy(id, "/docs/a.pdf", 2, time.Now(), []DocPassage{{N: 1, Page: 1, Text: "x"}, {N: 2, Page: 3, Text: "y"}}, ""); err != nil {
		t.Fatal(err)
	}

	docs, _ := d.IndexedDocuments("m")
	if len(docs) != 1 || docs[0].Reason != "" || docs[0].Pages != 3 {
		t.Fatalf("%+v", docs)
	}

	if _, err := d.IndexDocumentWhy(id, "/docs/a.pdf", 3, time.Now(), nil, ReasonUnreadable); err != nil {
		t.Fatal(err)
	}

	docs, _ = d.IndexedDocuments("m")
	if docs[0].Reason != ReasonUnreadable || docs[0].Passages != 0 {
		t.Fatalf("%+v", docs)
	}

	if ps, _ := d.DocumentPassages(id); len(ps) != 0 {
		t.Fatalf("%+v", ps)
	}
}

func version(t *testing.T, db *DB) int {
	t.Helper()

	var v int
	if err := db.sql().QueryRow(`SELECT COALESCE(MAX(version),0) FROM schema_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}

	return v
}
