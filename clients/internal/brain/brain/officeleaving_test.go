package brain

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * commits is how many writes to the disk the database's journal holds: a time
 * limit says little on a busy computer, a number says the same on every one.
 * Every write ends with a page marked as its last. The journal is begun anew
 * only when nobody reads, so the caller keeps a reader.
 */
func commits(t *testing.T, path string) int {
	t.Helper()

	wal, err := os.ReadFile(path + "-wal")
	if err != nil || len(wal) < 32 {
		t.Fatalf("the journal: %d bytes, %v", len(wal), err)
	}

	size, n := int(binary.BigEndian.Uint32(wal[8:])), 0

	for at := 32; at+24+size <= len(wal) && bytes.Equal(wal[at+8:at+16], wal[16:24]); at += 24 + size {
		if binary.BigEndian.Uint32(wal[at+4:]) != 0 {
			n++
		}
	}

	return n
}

// returns leaves the office and joins it again, with everything read.
func (x *member) returns() {
	x.t.Helper()

	x.leave()
	x.world.at(x.world.clock().Add(time.Hour))
	x.world.join(x.admin, x.b, "Maria", office.Member, false)
	x.comesOver()
}

// What its person corrected of the line about the file itself ("has a text
// document called ...") came back with nothing: only what documents say did.
func TestACorrectionAboutAnOfficeFileComesBackWithIt(t *testing.T) {
	for _, dated := range []bool{false, true} {
		x := aMember(t)
		x.publish(agreedText("котел"))

		about := "document:" + learning.Portable(x.path)

		if dated {
			// Written on another day than the copy that comes back.
			if err := os.Chtimes(x.path, time.Now(), time.Now().AddDate(0, 0, -9)); err != nil {
				t.Fatal(err)
			}

			if err := x.b.DB.ReadAgain(about); err != nil {
				t.Fatal(err)
			}

			readAll(x.b)
		}

		facts, err := x.b.DB.FactsFromSource(about)
		if err != nil || len(facts) != 1 {
			t.Fatalf("what is known of the file: %+v %v", facts, err)
		}

		if dated && !strings.Contains(facts[0].Content, time.Now().AddDate(0, 0, -9).Format("2006-01-02")) {
			t.Fatalf("not of that day: %+v", facts)
		}

		mine, err := x.b.CorrectFact(context.Background(), facts[0].ID, "The price list of the office, the one that counts.")
		if err != nil {
			t.Fatal(err)
		}

		x.leave()

		if living(t, x.b, mine) {
			t.Errorf("dated %v: believed with no office", dated)
		}

		x.returns()

		facts, err = x.b.DB.FactsFromSource(about)
		if err != nil || !living(t, x.b, mine) || len(facts) != 1 {
			t.Errorf("dated %v: back in the office the correction is believed %v, of the file: %+v %v", dated, living(t, x.b, mine), facts, err)
		}

		// Another office with a file of that name has nothing of it.
		x.moveOn()
		x.publish(anotherText("котел"))

		if living(t, x.b, mine) {
			t.Errorf("dated %v: believed in another office", dated)
		}
	}
}

// Leaving is one step for its person: it was one write to the disk for every
// document and every line, ten seconds in a large office.
func TestLeavingALargeOfficeIsAFewWrites(t *testing.T) {
	x := aMember(t)
	x.publish(agreedText("котел"))

	for _, card := range x.cards()[:1] {
		x.decide(card, true)
	}

	const documents = 1500

	raw, err := sql.Open("sqlite", x.b.DBPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()

	tx, err := raw.Begin()
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	folder := learning.Portable(OfficeMirror(x.b.Root)) + "/documents/"

	for i := range documents {
		source := fmt.Sprintf("reading:%sd%d.txt", folder, i)

		for _, q := range []string{
			`INSERT INTO lessons (content, status, confidence, source, created_at, updated_at) VALUES ('x', 'promoted', 'high', ?, ?, ?)`,
			`INSERT INTO lessons (content, status, confidence, source, created_at, updated_at) VALUES ('y', 'proposed', 'high', ?, ?, ?)`,
			`INSERT INTO knowledge_facts (category, content, source, created_at, updated_at) VALUES ('document', 'x', ?, ?, ?)`,
		} {
			if _, err := tx.Exec(q, source, now, now); err != nil {
				t.Fatal(err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	for i := range documents {
		path := filepath.Join(OfficeMirror(x.b.Root), "documents", fmt.Sprintf("d%d.txt", i))
		if _, err := x.b.DB.IndexDocumentWhy(0, path, 1, time.Now(), nil, ""); err != nil {
			t.Fatal(err)
		}
	}

	reader, err := raw.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback()

	var rows int
	if err := reader.QueryRow(`SELECT COUNT(*) FROM lessons`).Scan(&rows); err != nil {
		t.Fatal(err)
	}

	before, began := commits(t, x.b.DBPath), time.Now()
	x.leave()

	n := commits(t, x.b.DBPath) - before
	t.Logf("%d writes to the disk, %s", n, time.Since(began).Round(time.Millisecond))

	if n < 1 || n > 100 {
		t.Errorf("%d writes to the disk for %d documents", n, documents)
	}

	sources, err := x.b.DB.LivingSources()
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range sources {
		if x.b.ofTheOffice(s) {
			t.Fatalf("still believed: %s", s)
		}
	}

	if waiting, err := x.b.DB.WaitingSources(); err != nil || len(waiting) != 0 {
		t.Errorf("still waiting: %d %v", len(waiting), err)
	}

	docs, _ := x.b.DB.IndexedDocuments("bge-m3")
	for _, d := range docs {
		if strings.HasPrefix(d.Path, OfficeMirror(x.b.Root)) {
			t.Fatalf("still in the index: %s", d.Path)
		}
	}
}

// asMeant takes two lines that differ only in the file they name for alike,
// as the model for meaning does.
type asMeant struct{ fixedEmbedder }

func (e asMeant) Embed(ctx context.Context, text string) ([]float32, error) {
	if _, said, ok := strings.Cut(text, " says: "); ok {
		text = said
	}

	return e.fixedEmbedder.Embed(ctx, text)
}

var onlyOnce atomic.Int64

// onlyHere is agreedText with sentences no other document of this process
// has, also when the test is run again: a sentence in several is a form's.
func onlyHere(about string) string {
	return agreedText(fmt.Sprintf("%s модел %d", about, onlyOnce.Add(1)))
}

// aMemberWhoAgreed agreed to everything a document of the office says, and the
// first of its lines.
func aMemberWhoAgreed(t *testing.T, text string) (*member, string) {
	t.Helper()

	x := aMember(t)
	x.b.Learner.Curator.Embedder = asMeant{}

	x.publish(text)

	cards := x.cards()
	if len(cards) != 3 {
		t.Fatalf("%d cards", len(cards))
	}

	for _, card := range cards {
		x.decide(card, true)
	}

	return x, cards[0].Content
}

// A person's own copy of a document of the office said nothing new while the
// office's was believed, and nothing at all once the office was left.
func TestTheirOwnCopyOutlivesTheOffices(t *testing.T) {
	text, twice := onlyHere("камина"), onlyHere("бойлер на газ")

	x, _ := aMemberWhoAgreed(t, text)

	own := written(t, filepath.Join(places.Knowledge(x.b.Root), "Мои цени.txt"), text)
	readAll(x.b)

	x.leave()
	readAll(x.b)

	facts, err := x.b.DB.FactsFromSource("reading:" + learning.Portable(own))
	if err != nil || len(facts) != 3 {
		t.Errorf("their own document is known by %d of its three lines (%v): %+v", len(facts), err, facts)
	}

	// Two copies of their own are still remembered once.
	known := 0

	for _, name := range []string{"Бойлери.txt", "Бойлери, копие.txt"} {
		path := written(t, filepath.Join(places.Knowledge(x.b.Root), name), twice)
		readAll(x.b)

		facts, _ := x.b.DB.FactsFromSource("reading:" + learning.Portable(path))
		known += len(facts)
	}

	if known != 3 {
		t.Errorf("two copies of their own with three lines are %d memories", known)
	}
}

// And what they said themselves, in the same words.
func TestWhatTheySaidThemselvesOutlivesTheOffice(t *testing.T) {
	x, line := aMemberWhoAgreed(t, onlyHere("радиатор"))

	id, err := x.b.DB.AddLesson(0, line, learning.StatusProposed, "high", "")
	if err != nil {
		t.Fatal(err)
	}

	l, err := x.b.DB.Lesson(id)
	if err != nil {
		t.Fatal(err)
	}

	told := x.decide(*l, true)
	x.leave()

	if told.FactID == 0 || !living(t, x.b, told.FactID) {
		t.Errorf("it went with the office: %+v", told)
	}
}
