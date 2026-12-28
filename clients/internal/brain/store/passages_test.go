package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A document read again replaces its passages whole; vectors of another
// model count as missing; a forgotten document takes its passages with it.
func TestThePassageIndex(t *testing.T) {
	d := open(t)
	when := time.Date(2026, 12, 6, 10, 0, 0, 123, time.UTC)

	id, err := d.IndexDocument(0, "/docs/наем.pdf", 1200, when, []DocPassage{
		{N: 1, Page: 1, FirstLine: 1, LastLine: 4, Text: "Наемът се плаща до пето число."},
		{N: 2, Page: 2, FirstLine: 1, LastLine: 2, Text: "Депозитът е два наема."},
	})
	if err != nil || id == 0 {
		t.Fatal(id, err)
	}

	docs, _ := d.IndexedDocuments("bge-m3")
	if len(docs) != 1 || docs[0].Path != "/docs/наем.pdf" || docs[0].Size != 1200 ||
		!docs[0].Modified.Equal(when) || docs[0].Passages != 2 || docs[0].Embedded != 0 {
		t.Fatalf("%+v", docs)
	}

	todo, _ := d.PassagesToEmbed("bge-m3", 10)
	if len(todo) != 2 {
		t.Fatalf("%+v", todo)
	}

	beforeVector, _ := d.PassageIndexGeneration()

	if err := d.SetPassageVector(todo[0].ID, "bge-m3", []float32{1, 0}); err != nil {
		t.Fatal(err)
	}

	if afterVector, _ := d.PassageIndexGeneration(); afterVector == beforeVector {
		t.Error("a new vector did not change the generation")
	}

	if n, _ := d.CountPassagesToEmbed("bge-m3"); n != 1 {
		t.Errorf("%d left for bge-m3", n)
	}

	if n, _ := d.CountPassagesToEmbed("other"); n != 2 {
		t.Errorf("%d left for another model", n)
	}

	all, _ := d.IndexedPassages("bge-m3")
	if len(all) != 2 || all[0].Path != "/docs/наем.pdf" || len(all[0].Vector) != 2 || all[1].Vector != nil ||
		all[1].Page != 2 || all[1].Text != "Депозитът е два наема." {
		t.Fatalf("%+v", all)
	}

	if other, _ := d.IndexedPassages("other"); other[0].Vector != nil {
		t.Error("a vector of another model was given")
	}

	before, _ := d.PassageIndexGeneration()

	if _, err := d.IndexDocument(id, "/docs/наем.pdf", 1300, when.Add(time.Hour), []DocPassage{
		{N: 1, FirstLine: 1, LastLine: 1, Text: "Нов текст."},
	}); err != nil {
		t.Fatal(err)
	}

	after, _ := d.PassageIndexGeneration()
	if before == after {
		t.Error("the generation did not change")
	}

	all, _ = d.IndexedPassages("bge-m3")
	if len(all) != 1 || all[0].Text != "Нов текст." || all[0].Vector != nil {
		t.Fatalf("%+v", all)
	}

	// The vector of a passage that is gone lands nowhere.
	if err := d.SetPassageVector(todo[1].ID, "bge-m3", []float32{0, 1}); err != nil {
		t.Fatal(err)
	}

	if err := d.ForgetIndexedDocument(id); err != nil {
		t.Fatal(err)
	}

	docs, _ = d.IndexedDocuments("bge-m3")
	all, _ = d.IndexedPassages("bge-m3")

	if len(docs) != 0 || len(all) != 0 {
		t.Errorf("%d documents and %d passages left", len(docs), len(all))
	}

	if _, err := d.IndexDocument(id, "/docs/x", 1, when, nil); err == nil {
		t.Error("a forgotten document was indexed again under its old row")
	}
}

func TestThePassageIndexIsSealed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")

	d, err := OpenSealed(path, sealKey(t))
	if err != nil {
		t.Fatal(err)
	}

	id, err := d.IndexDocument(0, "/home/x/Договор с Петров.pdf", 10, time.Now(), []DocPassage{
		{N: 1, FirstLine: 1, LastLine: 1, Text: "Неустойката е три хиляди евро."},
	})
	if err != nil {
		t.Fatal(err)
	}

	all, _ := d.IndexedPassages("m")
	if len(all) != 1 || all[0].Path != "/home/x/Договор с Петров.pdf" {
		t.Fatalf("%+v %d", all, id)
	}

	// A vector no other row could hold by chance, to look for on disk.
	vector := []float32{0.123456789, -98765.4321, 31415.9265}
	_ = d.SetPassageVector(all[0].ID, "m", vector)

	if again, _ := d.IndexedPassages("m"); len(again[0].Vector) != 3 || again[0].Vector[1] != vector[1] {
		t.Fatalf("%+v", again)
	}

	d.Close()

	raw, _ := os.ReadFile(path)
	wal, _ := os.ReadFile(path + "-wal")

	for _, word := range []string{"Петров", "Неустойката", "три хиляди", string(EncodeVector(vector))} {
		if strings.Contains(string(raw)+string(wal), word) {
			t.Errorf("%q is readable on disk", word)
		}
	}
}

// The passages of the documents named come after everybody else's.
func TestSomeDocumentsPassagesWaitBehindTheOthers(t *testing.T) {
	d := open(t)

	guide, err := d.IndexDocument(0, "/docs/guide.md", 1, time.Now(), []DocPassage{{N: 1, Text: "guide"}})
	if err != nil {
		t.Fatal(err)
	}

	_, _ = d.IndexDocument(0, "/docs/lease.txt", 1, time.Now(), []DocPassage{{N: 1, Text: "lease"}})

	for _, c := range []struct {
		later []int64
		want  string
	}{{nil, "guide"}, {[]int64{guide}, "lease"}, {[]int64{guide, 9999}, "lease"}} {
		todo, err := d.PassagesToEmbed("bge-m3", 1, c.later...)
		if err != nil || len(todo) != 1 || todo[0].Text != c.want {
			t.Errorf("later %v: %+v %v", c.later, todo, err)
		}
	}
}
