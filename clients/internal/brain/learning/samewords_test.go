package learning

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unicode/utf16"

	"pn-scripts-assistant/internal/brain/store"
)

// allAlike is a model for meaning to which every two sentences are 0.99 the
// same, as the real ones are to two that differ in a number or a "not".
type allAlike struct{ apart }

func (e allAlike) Embed(ctx context.Context, text string) ([]float32, error) {
	own, err := e.apart.Embed(ctx, text)

	vec := make([]float32, len(own)+1)
	vec[0] = 10

	copy(vec[1:], own)

	return vec, err
}

// Two sentences a model takes for one are one memory only when they are the
// same words in the same order.
func TestOnlyTheSameWordsAreTheSameMemory(t *testing.T) {
	ctx := context.Background()

	a, _ := allAlike{}.Embed(ctx, "one")
	b, _ := allAlike{}.Embed(ctx, "two")

	if near := store.Cosine(a, b); near < DuplicateThreshold || math.Abs(near-0.99) > 0.02 {
		t.Fatalf("the stand-in takes two texts for %.3f alike", near)
	}

	for _, c := range []struct {
		name, first, second string
		same                bool
	}{
		{"a price", "The lift costs 300 euro a year.", "The lift costs 410 euro a year.", false},
		{"a price in Bulgarian", "Монтажът струва 300 евро без данък.", "Монтажът струва 410 евро без данък.", false},
		{"a price with a sign", "The lift costs €300 a year.", "The lift costs $300 a year.", false},
		{"a decimal", "The rate is 1.5 percent.", "The rate is 15 percent.", false},
		{"per cent or a number", "The discount is 5% of it.", "The discount is 5 of it.", false},
		{"below zero", "It is kept at -18 degrees.", "It is kept at 18 degrees.", false},
		{"a date", "The lease ends on 28.12.2026.", "The lease ends on 28.12.2027.", false},
		{"a month", "The lease ends on the last day of May.", "The lease ends on the last day of June.", false},
		{"an hour", "We open at 9:00 every day.", "We open at 9:30 every day.", false},
		{"a unit", "The pipe is 20 mm wide.", "The pipe is 20 cm wide.", false},
		{"a currency", "The fee is 50 euro.", "The fee is 50 leva.", false},
		{"not", "Delivery is included in the price.", "Delivery is not included in the price.", false},
		{"not, in Bulgarian", "Доставката е включена в цената.", "Доставката не е включена в цената.", false},
		{"without", "The price is with tax.", "The price is without tax.", false},
		{"a name", "Maria signs the contracts.", "Elena signs the contracts.", false},
		{"who to whom", "Maria pays Ivan every month.", "Ivan pays Maria every month.", false},
		{"asked, not said", "The lease ends in May.", "The lease ends in May?", false},

		{"case, spaces and stops", "The lift costs 300 euro, a year.", "the  lift costs 300 euro a year", true},
		{"quotes", "The office is called „Север“.", "The office is called \"Север\".", true},
		{"a dash", "The lift - 300 euro.", "The lift: 300 euro", true},
		{"from two files", "a.txt, a text document at /a/a.txt, says: The lift costs 300 euro.", "b.pdf, a PDF document at /b/b.pdf, says: The lift costs 300 euro.", true},
		{"from a file and said", "a.txt, a text document at /a/a.txt, says: The lift costs 300 euro.", "The lift costs 300 euro.", true},

		// Not known to be the same: remembered twice, and nothing is lost.
		{"a number written otherwise", "It costs 1 200 euro.", "It costs 1,200 euro.", false},
		{"a number with no gap", "It costs 1 200 euro.", "It costs 1200 euro.", false},
		{"a date written otherwise", "It ends on 28.12.2026.", "It ends on 28 December 2026.", false},
		{"other words for it", "The lift costs 300 euro.", "The price of the lift is 300 euro.", false},

		// The program's own sentences about files stay as they were.
		{"a project in two places", `Alex has a Go project called "shop" at /home/shop, last modified 2026-12-01.`, `Alex has a Go project called "shop" at /media/shop, last modified 2026-12-01.`, true},
	} {
		w := testWorker(t, allAlike{}, nil)

		keep := func(text string) Promotion {
			id, err := w.DB.AddLesson(0, text, StatusProposed, "high", "")
			if err != nil {
				t.Fatal(err)
			}

			l, _ := w.DB.Lesson(id)

			p, err := w.Curator.PromoteFor(ctx, *l)
			if err != nil {
				t.Fatal(err)
			}

			return p
		}

		if first := keep(c.first); first.ID == 0 {
			t.Fatalf("%s: %+v", c.name, first)
		}

		if second := keep(c.second); (second.NotKept == NotKeptKnown) != c.same || (second.ID != 0) == c.same {
			t.Errorf("%s: %q after %q is %+v", c.name, c.second, c.first, second)
		}
	}
}

// refusing is a model for the memory that answers and refuses some lines.
type refusing struct {
	apart
	line string
}

func (e refusing) Embed(ctx context.Context, text string) ([]float32, error) {
	if text == e.line {
		return nil, errors.New("input refused")
	}

	return e.apart.Embed(ctx, text)
}

// One line a working model will never take: the document is tried a few
// times and then let be, and its other lines are remembered.
func TestALineTheModelRefusesIsNotTriedForEver(t *testing.T) {
	const bad = "The second line of this document is refused."

	w := testWorker(t, refusing{line: bad}, nil)
	source := "document:" + aFile(t, "a.txt", nil)
	obs := Observations{{Content: "The first line of this document is taken.", Source: source}, {Content: bad, Source: source}}

	for pass := 1; pass <= MostMisses; pass++ {
		if _, err := w.Ingest(context.Background(), obs, nil); err != nil {
			t.Fatal(err)
		}

		waits, err := w.DB.WaitingToBeReadAgain()
		if err != nil || (waits == 1) != (pass < MostMisses) {
			t.Errorf("after pass %d %d places are to be read again (%v)", pass, waits, err)
		}
	}

	if facts, _ := w.DB.FactsFromSource(source); len(facts) != 1 {
		t.Errorf("remembered: %+v", facts)
	}
}

func aFile(t *testing.T, name string, raw []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

// The same words in another encoding are the same words, and of a file in one
// that is not read nobody says that a line is gone from it.
func TestAnotherEncodingIsNotAnotherText(t *testing.T) {
	const line = "Наемът на офиса е 900 евро на месец без данък."

	utf16le := []byte{0xFF, 0xFE}
	utf16be := []byte{0xFE, 0xFF}

	for _, u := range utf16.Encode([]rune(line + "\r\n")) {
		utf16le = binary.LittleEndian.AppendUint16(utf16le, u)
		utf16be = binary.BigEndian.AppendUint16(utf16be, u)
	}

	kept := "a.txt, a text document at /a/a.txt, says: " + line

	for name, c := range map[string]struct {
		raw         []byte
		read, stays bool
	}{
		"UTF-8":                    {[]byte(line + "\n"), true, true},
		"UTF-8 with a mark":        {append([]byte{0xEF, 0xBB, 0xBF}, line...), true, true},
		"UTF-16":                   {utf16le, true, true},
		"UTF-16, the other way":    {utf16be, true, true},
		"an old Cyrillic encoding": {[]byte{0xCD, 0xE0, 0xE5, 0xEC, 0xFA, 0xF2, 0x20, 0x39, 0x30, 0x30}, false, true},
		"emptied":                  {[]byte("\r\n"), false, false},
		"emptied, in UTF-16":       {[]byte{0xFF, 0xFE, '\r', 0, '\n', 0}, false, false},
	} {
		// A line in several documents would be taken for a form's.
		repeated.Forget()

		path := aFile(t, "a.txt", c.raw)
		said := ReadContents(context.Background(), ContentsWanted([]Document{{Path: path, Name: "a.txt", Kind: "text"}}), "Alex")

		read := slices.ContainsFunc(said, func(o Observation) bool { return sameSaid(o.Content, kept) })
		if stays := said.StillSays(context.Background(), kept); read != c.read || stays != c.stays {
			t.Errorf("%s: read %v, still said %v", name, read, stays)
		}

		whole, err := WholeTextOf(context.Background(), path)
		if err != nil || (whole != "" && whole != "\r\n") != c.read {
			t.Errorf("%s: for the index %q %v", name, whole, err)
		}
	}
}
