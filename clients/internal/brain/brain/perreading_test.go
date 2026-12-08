package brain

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
)

/*
 * Forgetting still works on a document whose every line is kept now (review
 * of interface 2.0 step 3): each yes to one reading stays, a line forgotten
 * on the Memory screen goes and comes back with Undo, and when the file is
 * deleted every line of it goes.
 */
func TestEveryLineOfADocumentIsKeptAndForgotten(t *testing.T) {
	b := testBrain(t)

	// A yes is stored with its embedding: its own stand-in, so the test
	// asks no Ollama (on this computer one answers, on CI none does).
	b.Learner.Curator.Embedder = fixedEmbedder{}

	ctx := context.Background()

	folder := t.TempDir()
	if _, err := places.Watch(b.Root, folder, "work", "everything"); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(folder, "contract.md")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	source := learning.ReadingSource(path)

	rep, err := b.Learner.Ingest(ctx, learning.Observations{
		{Content: "contract.md says the rent is 900.", Source: source},
		{Content: "contract.md says it ends in May.", Source: source},
		{Content: "contract.md says the deposit is 1800.", Source: source},
	}, nil)
	if err != nil || rep.Waiting != 3 {
		t.Fatalf("%+v %v", rep, err)
	}

	waiting, _ := b.DB.LessonsByStatus(learning.StatusProposed, 10)

	var facts []int64

	for _, l := range waiting {
		d, err := b.DecideLessonInTheWindow(ctx, l.ID, true)
		if err != nil || d.FactID == 0 {
			t.Fatalf("yes to %q: %+v %v", l.Content, d, err)
		}

		facts = append(facts, d.FactID)
	}

	for _, id := range facts {
		if !living(t, b, id) {
			t.Fatalf("fact %d of the three yeses is not believed", id)
		}
	}

	if err := b.ForgetFact(facts[1]); err != nil || living(t, b, facts[1]) || !living(t, b, facts[0]) || !living(t, b, facts[2]) {
		t.Fatalf("forgetting one line: %v", err)
	}

	if err := b.BringBackFact(facts[1]); err != nil || !living(t, b, facts[1]) {
		t.Fatalf("Undo of forgetting one line: %v", err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	b.forgetWhatIsGone()

	for _, id := range facts {
		if living(t, b, id) {
			t.Errorf("fact %d of a deleted file is still believed", id)
		}
	}
}

/*
 * A yes that keeps nothing says why: the document no longer says it, not
 * "already knew that" (review pass 1, finding 6). A no is the person's and
 * the same line is not asked again.
 */
func TestAYesThatKeepsNothingSaysWhy(t *testing.T) {
	b := testBrain(t)

	// A yes is stored with its embedding: its own stand-in, so the test
	// asks no Ollama (on this computer one answers, on CI none does).
	b.Learner.Curator.Embedder = fixedEmbedder{}

	ctx := context.Background()
	source := "reading:/docs/lease.pdf"

	b.Learner.Ingest(ctx, learning.Observations{
		{Content: "lease.pdf says it ends in May.", Source: source},
		{Content: "lease.pdf says pets are not allowed.", Source: source},
	}, nil)

	older, _ := b.DB.LessonsByStatus(learning.StatusProposed, 10)

	b.Learner.Ingest(ctx, learning.Observations{{Content: "lease.pdf says it ends in June.", Source: source}}, nil)

	d, err := b.DecideLessonInTheWindow(ctx, older[0].ID, true)
	if err != nil || d.FactID != 0 || d.Duplicate || d.NotKept != learning.NotKeptNoLongerSaid {
		t.Fatalf("a yes to a line the document no longer says: %+v %v", d, err)
	}

	if d, err := b.DecideLessonInTheWindow(ctx, older[1].ID, false); err != nil || d.Status != learning.StatusRejected {
		t.Fatalf("a no: %+v %v", d, err)
	}

	if declined, _ := b.DB.Declined(source); len(declined) != 1 {
		t.Fatalf("the no is not marked as the person's: %q", declined)
	}
}
