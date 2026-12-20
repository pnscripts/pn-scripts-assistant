package brain

import (
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/business/seat"
)

/*
 * Review pass 4 of 2.0.0, finding 2: leaving an office reads up to
 * seat.MostWaiting deeds at once and counts the rest. The record gives
 * as many as are asked for (not the store's one page), and counts in one
 * asking.
 */
func TestTheOfficeReadsAsManyDeedsAsLeavingAsksAndCountsTheRest(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	const made = 1300

	for i := 0; i < made; i++ {
		if _, err := db.AddDeed(store.Deed{Tool: "read_file", Summary: "Read a file", Outcome: "done"}); err != nil {
			t.Fatal(err)
		}
	}

	src := officeDeeds{db: db}

	got, err := src.After(0, seat.MostWaiting)
	if err != nil || len(got) != made {
		t.Fatalf("asked for %d, got %d (%v)", seat.MostWaiting, len(got), err)
	}

	for i := 1; i < len(got); i++ {
		if got[i].ID <= got[i-1].ID {
			t.Fatalf("not in order at %d: %d after %d", i, got[i].ID, got[i-1].ID)
		}
	}

	if few, _ := src.After(got[9].ID, 5); len(few) != 5 || few[0].ID != got[10].ID {
		t.Errorf("five after the tenth: %+v", few)
	}

	var counter seat.Deeds = src
	c, ok := counter.(seat.DeedCounter)

	if !ok {
		t.Fatal("the office's record cannot count")
	}

	if n, err := c.CountAfter(got[99].ID); err != nil || n != made-100 {
		t.Errorf("after the hundredth: %d (%v), want %d", n, err, made-100)
	}
}
