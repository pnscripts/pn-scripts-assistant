package store

import (
	"errors"
	"strings"
	"testing"
)

/*
 * A brain's memory is embedded by one model, and the store says which.
 *
 * Vectors of two models are never compared: the numbers would combine into a
 * likeness that means nothing, and nothing would look wrong. Before 1.6 only
 * the settings named the model, so a settings file changed by hand (or a new
 * default) made the next question be compared with vectors another model had
 * written. Different sizes were skipped; the same size was compared.
 */
func TestTheStoreSaysWhichModelItsMemoryWasEmbeddedBy(t *testing.T) {
	if len(migrations) < 47 || !strings.Contains(migrations[46], "CREATE TABLE IF NOT EXISTS memory_embedder") {
		t.Fatalf("migration 47 is not the memory's embedder (%d migrations)", len(migrations))
	}

	db := open(t)

	if model, err := db.MemoryEmbedder(); err != nil || model != "" {
		t.Fatalf("a new store names %q: %v", model, err)
	}

	if err := db.SetMemoryEmbedder("nomic-embed-text"); err != nil {
		t.Fatal(err)
	}

	if err := db.SetMemoryEmbedder("bge-m3"); err != nil {
		t.Fatal(err)
	}

	if model, err := db.MemoryEmbedder(); err != nil || model != "bge-m3" {
		t.Fatalf("the store names %q after being told bge-m3: %v", model, err)
	}

	if err := db.SetMemoryEmbedder("  "); err == nil {
		t.Error("an empty name was written down as the memory's model")
	}
}

/*
 * Changing the model replaces every vector and the name together, or
 * nothing. One fact at a time (as before 1.6) a failure half way left the
 * first facts with the new model's vectors under the old model's name.
 */
func TestEveryVectorAndTheNameChangeTogetherOrNotAtAll(t *testing.T) {
	db := open(t)

	first, err := db.AddFact("note", "the office is on Lipa street", []float32{1, 0, 0})
	if err != nil {
		t.Fatal(err)
	}

	second, err := db.AddFact("note", "the rent is paid on the fifth", []float32{0, 1, 0})
	if err != nil {
		t.Fatal(err)
	}

	if err := db.SetMemoryEmbedder("old"); err != nil {
		t.Fatal(err)
	}

	// A fact that is not in the store: nothing may change.
	err = db.ReplaceEmbeddings("new", map[int64][]float32{first: {0, 0, 1}, second + 100: {0, 0, 1}})
	if err == nil {
		t.Fatal("a vector for a fact that does not exist was accepted")
	}

	if model, _ := db.MemoryEmbedder(); model != "old" {
		t.Errorf("the name moved to %q though the change failed", model)
	}

	found, err := db.Search([]float32{1, 0, 0}, 5, 0.9)
	if err != nil || len(found) != 1 || found[0].ID != first {
		t.Fatalf("the first fact's vector changed though the change failed: %v %v", found, err)
	}

	// An empty vector is no vector.
	if err := db.ReplaceEmbeddings("new", map[int64][]float32{first: {}}); err == nil {
		t.Error("an empty vector was accepted")
	}

	if err := db.ReplaceEmbeddings("new", map[int64][]float32{first: {0, 0, 1}, second: {0, 0, 1}}); err != nil {
		t.Fatal(err)
	}

	if model, _ := db.MemoryEmbedder(); model != "new" {
		t.Errorf("the name is %q after every vector was replaced", model)
	}

	found, err = db.Search([]float32{0, 0, 1}, 5, 0.9)
	if err != nil || len(found) != 2 {
		t.Fatalf("%d facts found by the new vectors: %v", len(found), err)
	}
}

/*
 * After the model is changed no vector of the old model is left anywhere.
 *
 * Re-indexing went over the facts in use. A fact that had been retired kept
 * its old vector, and came back with it when it was restored; a fact learned
 * while the new vectors were being worked out was not on the list at all.
 * Either one is a vector of another model among the ones a question is
 * compared with. So the change is refused while any fact with a vector is
 * left out of it, whatever state the fact is in.
 */
func TestChangingTheModelLeavesNoVectorOfTheOldOne(t *testing.T) {
	db := open(t)

	kept, err := db.AddFact("note", "the office is on Lipa street", []float32{1, 0, 0})
	if err != nil {
		t.Fatal(err)
	}

	retired, err := db.AddFact("note", "the rent is paid on the fifth", []float32{0, 1, 0})
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Retire(retired, "said to be wrong"); err != nil {
		t.Fatal(err)
	}

	if err := db.SetMemoryEmbedder("old"); err != nil {
		t.Fatal(err)
	}

	// Every fact that carries a vector is listed, the retired one too.
	listed, err := db.FactsWithVectors()
	if err != nil || len(listed) != 2 {
		t.Fatalf("%d facts with a vector listed: %v", len(listed), err)
	}

	// The retired fact left out: refused, and said to be a memory that
	// has more in it than was handed over.
	err = db.ReplaceEmbeddings("new", map[int64][]float32{kept: {0, 0, 1}})
	if !errors.Is(err, ErrMemoryChanged) {
		t.Fatalf("a change that left a retired fact's vector as it was: %v", err)
	}

	// A fact learned meanwhile, left out: refused as well.
	late, err := db.AddFact("note", "the meeting is on Tuesday", []float32{0.5, 0.5, 0})
	if err != nil {
		t.Fatal(err)
	}

	err = db.ReplaceEmbeddings("new", map[int64][]float32{kept: {0, 0, 1}, retired: {0, 0, 1}})
	if !errors.Is(err, ErrMemoryChanged) {
		t.Fatalf("a change that left out a fact learned meanwhile: %v", err)
	}

	if model, _ := db.MemoryEmbedder(); model != "old" {
		t.Errorf("the name moved to %q though the changes were refused", model)
	}

	if found, err := db.Search([]float32{1, 0, 0}, 5, 0.99); err != nil || len(found) != 1 {
		t.Errorf("the kept fact's vector changed though the changes were refused: %d found, %v", len(found), err)
	}

	// All of them: accepted, and the restored fact answers to the new
	// model's vector.
	if err := db.ReplaceEmbeddings("new", map[int64][]float32{kept: {0, 0, 1}, retired: {0, 0, 1}, late: {0, 0, 1}}); err != nil {
		t.Fatal(err)
	}

	if err := db.Restore(retired); err != nil {
		t.Fatal(err)
	}

	if found, err := db.Search([]float32{0, 0, 1}, 5, 0.99); err != nil || len(found) != 3 {
		t.Errorf("%d of 3 facts answer to the new model's vector: %v", len(found), err)
	}

	if found, err := db.Search([]float32{0, 1, 0}, 5, 0.99); err != nil || len(found) != 0 {
		t.Errorf("%d facts still answer to a vector of the old model: %v", len(found), err)
	}

	// A fact without a vector is nobody's: it is not asked for.
	if _, err := db.AddFact("note", "a thing learned with no model answering", nil); err != nil {
		t.Fatal(err)
	}

	if err := db.ReplaceEmbeddings("newer", map[int64][]float32{kept: {1, 1, 0}, retired: {1, 1, 0}, late: {1, 1, 0}}); err != nil {
		t.Errorf("a fact with no vector stood in the way: %v", err)
	}
}
