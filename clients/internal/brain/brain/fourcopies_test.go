package brain

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"pn-scripts-assistant/internal/brain/places"
)

/*
 * One list kept in four copies, of which the program takes the fourth for a
 * form: nothing in it is its own. It says the price all the same, so when the
 * others change one after another the price is not forgotten (tenth review,
 * 31.12.2026).
 */
func TestTheFourthCopyOfAListStillSaysItsPrice(t *testing.T) { theFourthCopy(t, false) }

// The same in a brain of 2.0.9, which wrote nothing down of the fourth, when
// the others are gone before that is made good: it is read again.
func TestTheFourthCopyIsReadAgainWhenItAloneIsLeft(t *testing.T) { theFourthCopy(t, true) }

func theFourthCopy(t *testing.T, from209 bool) {
	t.Helper()

	b := withNoGuides(t)
	b.ollama.BaseURL = "http://127.0.0.1:9"
	b.Learner.Curator.Embedder = away{is: new(atomic.Bool)}

	price := onlyHereLine("The price of a boat of kind %d is 300 euro for the whole of the year.")
	rest := []string{
		onlyHereLine("The boats of kind %d are handed over at the quay by the old mill."),
		onlyHereLine("The deposit for a boat of kind %d is given back on the same day."),
	}

	copies := make([]string, 4)
	for i, name := range []string{"2023", "2024", "2025", "2026"} {
		copies[i] = written(t, filepath.Join(places.Knowledge(b.Root), "Boats "+name+".txt"), text(append([]string{price}, rest...)...))
		readAll(b)
	}

	times := func() int {
		t.Helper()

		facts, err := b.DB.AllFacts()
		if err != nil {
			t.Fatal(err)
		}

		n := 0
		for _, f := range facts {
			if tail(f.Content) == price {
				n++
			}
		}

		return n
	}

	if from209 {
		// It left no line of the fourth, and its first three go before the
		// next version has looked who else says it.
		raw, err := sql.Open("sqlite", b.DBPath+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()

		for _, s := range []string{
			`DELETE FROM lessons WHERE status = 'rejected' AND source LIKE '%2026.txt'`,
			`INSERT OR IGNORE INTO says_unknown (source) SELECT DISTINCT source FROM lessons WHERE source LIKE 'reading:%'`,
		} {
			if _, err := raw.Exec(s); err != nil {
				t.Fatal(err)
			}
		}

		for _, path := range copies[:3] {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}

		b.forgetWhatIsGone()
		readAll(b)

		if n := times(); n != 1 {
			t.Errorf("the fourth copy alone: the price is believed %d times", n)
		}

		return
	}

	if n := times(); n != 1 {
		t.Fatalf("four copies: the price is believed %d times", n)
	}

	for _, path := range copies[:3] {
		savedAgain(t, path, text(slices.Concat([]string{onlyHereLine("The boats of kind %d are not hired out any more, from this spring on.")}, rest)...))
		readAll(b)

		if n := times(); n != 1 {
			t.Fatalf("%s dropped it: the price is believed %d times", filepath.Base(path), n)
		}
	}

	savedAgain(t, copies[3], text(rest...))
	readAll(b)

	if n := times(); n != 0 {
		t.Errorf("no copy says it: the price is believed %d times", n)
	}
}
