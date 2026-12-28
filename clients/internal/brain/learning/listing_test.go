package learning

import (
	"context"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
)

// The line about a file ends with the day it was last written. What its
// person corrected or forgot of it is not brought back by another day; a line
// they said nothing of is replaced by the newer one, as it was.
func TestAnotherDayDoesNotUndoWhatWasCorrectedAboutAFile(t *testing.T) {
	for _, what := range []string{"corrected", "forgotten", "untouched"} {
		db, err := store.Open(t.TempDir() + "/b.db")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()

		w := &Worker{DB: db, Curator: Curator{DB: db, Embedder: apart{}}}

		const source = "document:/docs/Prices.txt"

		say := func(day string) {
			t.Helper()

			line := `Alex has a text document called "Prices.txt" at /docs/Prices.txt, last modified ` + day + "."

			ids, err := db.AddReading(source, []store.NewLesson{{Content: line, Status: StatusValidated}})
			if err != nil {
				t.Fatal(err)
			}

			l, err := db.Lesson(ids[0])
			if err != nil {
				t.Fatal(err)
			}

			if _, err := w.Curator.Promote(context.Background(), *l); err != nil {
				t.Fatal(err)
			}
		}

		say("2026-12-01")

		facts, err := db.FactsFromSource(source)
		if err != nil || len(facts) != 1 {
			t.Fatalf("%+v %v", facts, err)
		}

		want := ""

		switch what {
		case "corrected":
			want = "The price list that counts."

			if _, ok, err := db.CorrectFact(facts[0].ID, want, store.CorrectedFrom+source, []float32{9, 9, 9}); err != nil || !ok {
				t.Fatal(ok, err)
			}
		case "forgotten":
			if err := db.Retire(facts[0].ID, store.ForgottenOnTheScreen); err != nil {
				t.Fatal(err)
			}
		case "untouched":
			want = `Alex has a text document called "Prices.txt" at /docs/Prices.txt, last modified 2026-12-20.`
		}

		say("2026-12-20")

		facts, err = db.FactsFromSource(source)
		if err != nil || want == "" && len(facts) != 0 || want != "" && (len(facts) != 1 || facts[0].Content != want) {
			t.Errorf("%s: %+v %v", what, facts, err)
		}
	}
}
