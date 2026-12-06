package store_test

import (
	"context"
	"crypto/sha256"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
)

// apart gives every text its own direction, so nothing is a duplicate of
// anything but itself.
type apart struct{}

func (apart) EmbedModel() string { return "apart" }

func (apart) Embed(_ context.Context, text string) ([]float32, error) {
	sum := sha256.Sum256([]byte(text))
	v := make([]float32, len(sum))

	for i, b := range sum {
		v[i] = float32(b) - 127.5
	}

	return v, nil
}

/*
 * A brain of interface 2.0 step 3 (43 migrations) lost facts: every line of a
 * reading retired the lines of the same reading before it. Upgraded, each
 * document that lost some is read once more on the next pass of its place,
 * and everything it says is in memory again; a document that lost nothing is
 * not read again, and nothing is read a third time.
 */
func TestAnUpgradedBrainReadsOnceMoreWhatItLost(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	learning.SetBrainRoot(root)
	t.Cleanup(func() { learning.SetBrainRoot("") })

	folder := places.Knowledge(root)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	write := func(name, text string) string {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}

		// Changed before it was read, so only the upgrade can make it read
		// again.
		old := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}

		return path
	}

	office := write("office.md", "# Office\n\n"+
		"The office opens at nine in the morning and closes at six in the evening every weekday.\n\n"+
		"Invoices for every client are sent on the first working day of each month.\n\n"+
		"The parking places behind the building belong to the company and are free for visitors.\n")
	plain := write("plain.md", "# Plain\n\n"+
		"The plain document says one thing worth remembering about the archive room downstairs.\n")

	// What the step 3 version did with them: every source listed and read,
	// and the lines of office.md each retiring the one before.
	docs, err := learning.ScanDocuments(folder)
	if err != nil {
		t.Fatal(err)
	}

	everything := learning.ReadContents(ctx, learning.FromDocuments(docs, "Alex"), "Alex")

	lines := map[string][]string{}
	for _, o := range everything {
		lines[o.Source] = append(lines[o.Source], o.Content)
	}

	officeReading, plainReading := learning.ReadingSource(office), learning.ReadingSource(plain)
	if len(lines[officeReading]) < 2 || len(lines[plainReading]) < 1 {
		t.Fatalf("the documents did not read as several lines and at least one: %q", lines)
	}

	dbPath := filepath.Join(t.TempDir(), "brain.sqlite")

	old, err := store.OpenAsOf(dbPath, 43)
	if err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	for source, said := range lines {
		// plain.md's reading had one line in that version.
		if source == plainReading {
			said = said[:1]
		}

		var previous int64

		for _, line := range said {
			at = at.Add(3 * time.Second)
			when := at.Format(time.RFC3339)

			res, err := old.SQL().Exec(`INSERT INTO lessons (content, status, confidence, source, created_at, updated_at)
				VALUES (?, 'promoted', 'high', ?, ?, ?)`, old.SealedText(line), source, when, when)
			if err != nil {
				t.Fatal(err)
			}

			lesson, _ := res.LastInsertId()
			vec, _ := apart{}.Embed(ctx, line)

			res, err = old.SQL().Exec(`INSERT INTO knowledge_facts
				(promoted_from_lesson_id, category, content, embedding, dimensions, source, created_at, updated_at)
				VALUES (?, 'document', ?, ?, ?, ?, ?, ?)`,
				lesson, old.SealedText(line), old.SealedVector(vec), len(vec), source, when, when)
			if err != nil {
				t.Fatal(err)
			}

			id, _ := res.LastInsertId()

			if previous != 0 {
				if err := old.Supersede(previous, id, "read again from "+office); err != nil {
					t.Fatal(err)
				}
			}

			previous = id
		}
	}

	if facts, _ := old.FactsFromSource(officeReading); len(facts) != 1 {
		t.Fatalf("the step 3 brain should hold one line of office.md: %+v", facts)
	}

	old.Close()

	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	if n, _ := db.WaitingToBeReadAgain(); n != 1 {
		t.Fatalf("%d documents to read again, want office.md alone", n)
	}

	worker := &learning.Worker{
		DB:      db,
		Curator: learning.Curator{DB: db, Embedder: apart{}},
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	place := places.Place{Path: folder, Kind: places.Documents}

	pass, err := places.Look(ctx, worker, db, "Alex", place)
	if err != nil {
		t.Fatal(err)
	}

	if pass.Took != 1 || pass.Learned != len(lines[officeReading])-1 {
		t.Errorf("the pass after the upgrade: %+v, want office.md alone and %d lines back", pass, len(lines[officeReading])-1)
	}

	facts, _ := db.FactsFromSource(officeReading)
	if len(facts) != len(lines[officeReading]) {
		t.Fatalf("office.md after the upgrade holds %d of its %d lines: %+v", len(facts), len(lines[officeReading]), facts)
	}

	if facts, _ := db.FactsFromSource(plainReading); len(facts) != 1 {
		t.Errorf("plain.md, which lost nothing, changed: %+v", facts)
	}

	if n, _ := db.WaitingToBeReadAgain(); n != 0 {
		t.Errorf("%d documents still to read again", n)
	}

	again, err := places.Look(ctx, worker, db, "Alex", place)
	if err != nil || again.New != 0 {
		t.Errorf("read a third time: %+v %v", again, err)
	}
}
