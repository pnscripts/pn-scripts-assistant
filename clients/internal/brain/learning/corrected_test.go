package learning

import (
	"context"
	"hash/fnv"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
)

// apart gives every text its own direction, so nothing is a duplicate.
type apart struct{}

func (apart) EmbedModel() string { return "apart" }

func (apart) Embed(_ context.Context, text string) ([]float32, error) {
	h := fnv.New32a()
	h.Write([]byte(text))
	v := make([]float32, 64)
	v[h.Sum32()%64] = 1

	return v, nil
}

/*
 * A document read again does not bring back the wording its person
 * corrected (review of the Memory screen, pass 2, 06.12.2026): a new
 * reading with other words replaces the correction, the old words do not.
 */
func TestAReadingDoesNotBringBackWhatItsPersonCorrected(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	c := Curator{DB: db, Embedder: apart{}}
	ctx := context.Background()
	source := "document:/docs/ivan.pdf"

	lesson := func(text string) store.Lesson {
		id, _ := db.AddLesson(0, text, StatusProposed, "high", source)
		l, _ := db.Lesson(id)

		return *l
	}

	first, err := c.Promote(ctx, lesson("Pay Ivan Ltd by the 15th."))
	if err != nil || first == 0 {
		t.Fatal(first, err)
	}

	vec, _ := apart{}.Embed(ctx, "Pay Ivan Ltd by the 10th.")

	corrected, ok, err := db.CorrectFact(first, "Pay Ivan Ltd by the 10th.", store.CorrectedFrom+source, vec)
	if err != nil || !ok {
		t.Fatal(err)
	}

	// The same old words, read again: the correction stands.
	if id, err := c.Promote(ctx, lesson("Pay Ivan Ltd by the 15th.")); err != nil || id != 0 {
		t.Errorf("the corrected wording came back as fact %d (%v)", id, err)
	}

	if believed, _ := db.Believed(corrected); !believed {
		t.Fatal("the person's correction was replaced by the words it corrected")
	}

	// New words in the document: they replace the correction.
	newer, err := c.Promote(ctx, lesson("Pay Ivan Ltd by the 20th."))
	if err != nil || newer == 0 {
		t.Fatal(newer, err)
	}

	if believed, _ := db.Believed(corrected); believed {
		t.Error("a new reading of the document left the old correction believed beside it")
	}

	// Read again as two lines, another first: the corrected words still
	// do not come back (review pass 3).
	if _, err := c.Promote(ctx, lesson("Office hours are 9 to 6.")); err != nil {
		t.Fatal(err)
	}

	if id, err := c.Promote(ctx, lesson("Pay Ivan Ltd by the 15th.")); err != nil || id != 0 {
		t.Errorf("the corrected wording came back after another line of the reading: %d (%v)", id, err)
	}
}
