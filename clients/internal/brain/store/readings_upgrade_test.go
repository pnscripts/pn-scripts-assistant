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

/*
 * A brain of step 3 with a document's cards partly decided: one said yes to,
 * one said no to, two waiting. Upgraded, the two waiting are one reading with
 * the decided ones, so a yes to each keeps it (review pass 1, finding 1); the
 * no is the person's and is not asked again; a later reading of the same
 * document, a minute and more after, is a reading of its own.
 */
func TestAnUpgradedBrainKeepsYesesToCardsDecidedInPart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "brain.sqlite")
	source := "reading:/docs/lease.pdf"
	lines := []string{
		"lease.pdf says the rent is 900.",
		"lease.pdf says it ends in May.",
		"lease.pdf says pets are not allowed.",
		"lease.pdf says the deposit is 1800.",
	}
	statuses := []string{"proposed", "promoted", "rejected", "proposed"}

	old, err := store.OpenAsOf(dbPath, 43)
	if err != nil {
		t.Fatal(err)
	}

	var ids []int64

	for i, line := range lines {
		when := time.Date(2026, 12, 1, 10, 0, i, 0, time.UTC).Format(time.RFC3339)

		res, err := old.SQL().Exec(`INSERT INTO lessons (content, status, confidence, source, created_at, updated_at)
			VALUES (?, ?, 'high', ?, ?, ?)`, old.SealedText(line), statuses[i], source, when, when)
		if err != nil {
			t.Fatal(err)
		}

		id, _ := res.LastInsertId()
		ids = append(ids, id)
	}

	vec, _ := apart{}.Embed(ctx, lines[1])
	if _, err := old.SQL().Exec(`INSERT INTO knowledge_facts
		(promoted_from_lesson_id, category, content, embedding, dimensions, source, created_at, updated_at)
		VALUES (?, 'document', ?, ?, ?, ?, '2026-12-01T10:05:00Z', '2026-12-01T10:05:00Z')`,
		ids[1], old.SealedText(lines[1]), old.SealedVector(vec), len(vec), source); err != nil {
		t.Fatal(err)
	}

	// And another document read twice, an hour apart, both waiting.
	var other []int64

	for _, when := range []string{"2026-12-01T10:00:00Z", "2026-12-01T10:00:40Z", "2026-12-01T11:00:00Z"} {
		res, err := old.SQL().Exec(`INSERT INTO lessons (content, status, confidence, source, created_at, updated_at)
			VALUES (?, 'proposed', 'high', 'reading:/docs/other.pdf', ?, ?)`, old.SealedText("other.pdf at "+when), when, when)
		if err != nil {
			t.Fatal(err)
		}

		id, _ := res.LastInsertId()
		other = append(other, id)
	}

	old.Close()

	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	for _, id := range ids {
		if r, _ := db.ReadingOf(id); r != ids[0] {
			t.Fatalf("lesson %d is of reading %d after the upgrade, want %d", id, r, ids[0])
		}
	}

	for i, want := range []int64{other[0], other[0], other[2]} {
		if r, _ := db.ReadingOf(other[i]); r != want {
			t.Errorf("other.pdf lesson %d is of reading %d, want %d", other[i], r, want)
		}
	}

	c := learning.Curator{DB: db, Embedder: apart{}}

	for _, i := range []int{3, 0} {
		l, _ := db.Lesson(ids[i])

		if got, err := c.PromoteFor(ctx, *l); err != nil || got.ID == 0 {
			t.Fatalf("yes to %q after the upgrade: %+v %v", l.Content, got, err)
		}
	}

	if facts, _ := db.FactsFromSource(source); len(facts) != 3 {
		t.Fatalf("believed after the yeses: %+v", facts)
	}

	declined, _ := db.Declined(source)
	if len(declined) != 1 || declined[0] != lines[2] {
		t.Fatalf("the person's no after the upgrade: %q", declined)
	}

	// Read again: nothing asked, the no not asked again.
	w := &learning.Worker{DB: db, Curator: c, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	var obs learning.Observations
	for _, line := range lines {
		obs = append(obs, learning.Observation{Content: line, Source: source})
	}

	rep, err := w.Ingest(ctx, obs, nil)
	if err != nil || rep.Waiting != 0 || rep.Rejected != 1 || rep.Duplicates != 3 {
		t.Fatalf("read again after the upgrade: %+v %v", rep, err)
	}
}

/*
 * A brain of before 1.6.0 whose two own documents say one line: the second
 * was turned away as known, and migration 44 marked that as its person's no.
 * After the update it is no no, so the line stays when the first document
 * drops it. A mark in another folder may be a real one and stays, and so does
 * a no given since the update.
 */
func TestALineTurnedAwayAsKnownIsNoNoAfterTheUpdate(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "brain.sqlite")

	old, err := store.OpenAsOf(dbPath, 43)
	if err != nil {
		t.Fatal(err)
	}

	add := func(db *store.DB, source, status, when string) int64 {
		t.Helper()

		res, err := db.SQL().Exec(`INSERT INTO lessons (content, status, confidence, source, created_at, updated_at)
			VALUES (?, ?, 'high', ?, ?, ?)`, db.SealedText("The warranty is thirty months."), status, source, when, when)
		if err != nil {
			t.Fatal(err)
		}

		id, _ := res.LastInsertId()

		return id
	}

	const (
		first   = "reading:@brain/knowledge/List A.txt"
		second  = "reading:@brain/knowledge/List B.txt"
		skill   = "reading:@brain/knowledge/skills/one/SKILL.md"
		watched = "reading:/docs/List C.txt"
	)

	add(old, first, "promoted", "2026-12-01T10:00:00Z")
	add(old, second, "rejected", "2026-12-01T10:01:00Z")
	add(old, second, "rejected", "2026-12-01T10:01:02Z") // of the same reading
	add(old, skill, "rejected", "2026-12-01T10:02:00Z")
	add(old, watched, "rejected", "2026-12-01T10:03:00Z")
	old.Close()

	// Used with a released version first, or taken straight to this one.
	for _, version := range []int{52, 0} {
		path := filepath.Join(t.TempDir(), "brain.sqlite")

		raw, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}

		since := map[string]int{}

		if version != 0 {
			released, err := store.OpenAsOf(path, version)
			if err != nil {
				t.Fatal(err)
			}

			id := add(released, first, "proposed", "2026-12-20T10:00:00Z")
			if err := released.DeclineLesson(id); err != nil {
				t.Fatal(err)
			}

			since[first] = 1
			released.Close()
		}

		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}

		for source, want := range map[string]int{first: since[first], second: 0, skill: 1, watched: 1} {
			if got, err := db.Declined(source); err != nil || len(got) != want {
				t.Errorf("by way of version %d: %s has %d lines its person said no to, want %d (%v)", version, source, len(got), want, err)
			}
		}

		if away, err := db.LinesTurnedAway(second); err != nil || len(away) != 2 {
			t.Errorf("by way of version %d: %d lines of the second are on record as turned away, want 2 (%v)", version, len(away), err)
		}

		db.Close()
	}
}
