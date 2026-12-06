package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * The Memory screen's store (interface 2.0 step 3): the facts it lists with
 * their sources, forgetting that can be undone and nothing else that can,
 * a correction that keeps the old wording behind it, and the two things a
 * deed now says (where it was decided, the file it changed).
 */

func TestMigration43AddsWhereADeedWasDecidedAndItsFile(t *testing.T) {
	if len(migrations) < 43 || !strings.Contains(migrations[42], "ALTER TABLE deeds ADD COLUMN decided_on") ||
		!strings.Contains(migrations[42], "ALTER TABLE deeds ADD COLUMN touched") {
		t.Fatal("migration 43 is not the deeds' decided_on and touched")
	}
}

func TestADeedKeepsWhereItWasDecidedAndTheFileSealed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")

	d, err := OpenSealed(path, sealKey(t))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := d.AddDeed(Deed{Tool: "write_file", Summary: "x", Outcome: "done", Changes: true,
		DecidedOn: DecidedOnDevice, Touched: "/home/you/zzq-lease-notes.txt"}); err != nil {
		t.Fatal(err)
	}

	// Anything but the one word is not kept as where it was decided.
	if _, err := d.AddDeed(Deed{Tool: "read_file", Summary: "y", Outcome: "done", DecidedOn: "my laptop"}); err != nil {
		t.Fatal(err)
	}

	all, _ := d.Deeds(DeedFilter{})
	if len(all) != 2 || all[1].DecidedOn != DecidedOnDevice || all[1].Touched != "/home/you/zzq-lease-notes.txt" || all[0].DecidedOn != "" {
		t.Fatalf("%+v", all)
	}

	one, _ := d.Deeds(DeedFilter{ID: all[1].ID})
	files, _ := d.Deeds(DeedFilter{Tools: []string{"write_file", "edit_file"}})

	if len(one) != 1 || one[0].ID != all[1].ID || len(files) != 1 || files[0].Tool != "write_file" {
		t.Fatalf("%+v %+v", one, files)
	}

	d.Close()

	raw, _ := os.ReadFile(path)
	wal, _ := os.ReadFile(path + "-wal")

	if strings.Contains(string(raw)+string(wal), "zzq-lease") {
		t.Error("the file a deed changed is readable on disk")
	}
}

func TestOnlyAForgottenFactIsBroughtBack(t *testing.T) {
	d := open(t)

	kept, _ := d.AddFactFrom("document", "The lease renews on 18 December.", "document:/docs/lease.pdf", []float32{1, 0})
	gone, _ := d.AddFact("conversation", "Answers in Bulgarian, short.", []float32{0, 1})
	retired, _ := d.AddFact("conversation", "An old one.", []float32{0, 1})

	if err := d.Retire(retired, "it came from a file that is gone"); err != nil {
		t.Fatal(err)
	}

	facts, err := d.BelievedFacts()
	if err != nil || len(facts) != 2 || facts[0].ID != gone || facts[1].Source != "document:/docs/lease.pdf" {
		t.Fatalf("%+v %v", facts, err)
	}

	if ok, err := d.ForgetBelieved(gone); !ok || err != nil {
		t.Fatalf("forgetting: %v %v", ok, err)
	}

	if ok, _ := d.ForgetBelieved(gone); ok {
		t.Error("a fact was forgotten twice")
	}

	if facts, _ := d.BelievedFacts(); len(facts) != 1 || facts[0].ID != kept {
		t.Fatalf("still listed after forgetting: %+v", facts)
	}

	if ok, _ := d.BringBackForgotten(retired); ok {
		t.Error("a fact retired for another reason was brought back")
	}

	if ok, err := d.BringBackForgotten(gone); !ok || err != nil {
		t.Fatalf("bringing back: %v %v", ok, err)
	}

	if facts, _ := d.BelievedFacts(gone, retired); len(facts) != 1 || facts[0].ID != gone {
		t.Fatalf("%+v", facts)
	}
}

func TestACorrectionReplacesTheFactAndKeepsTheOldWording(t *testing.T) {
	d := open(t)

	old, _ := d.AddFactFrom("document", "Pay Ivan Ltd by the 15th.", "document:/docs/ivan.pdf", []float32{1, 0})

	newID, ok, err := d.CorrectFact(old, "Pay Ivan Ltd by the 10th.", "you:document:/docs/ivan.pdf", []float32{0.9, 0.1})
	if err != nil || !ok || newID == 0 {
		t.Fatalf("%d %v %v", newID, ok, err)
	}

	facts, _ := d.BelievedFacts()
	if len(facts) != 1 || facts[0].ID != newID || facts[0].Content != "Pay Ivan Ltd by the 10th." ||
		facts[0].Category != "document" || facts[0].Source != "you:document:/docs/ivan.pdf" {
		t.Fatalf("%+v", facts)
	}

	if believed, _ := d.Believed(old); believed {
		t.Error("the old wording is still believed")
	}

	// Kept, not deleted, and a correction is not something "bring back" undoes.
	if ok, _ := d.BringBackForgotten(old); ok {
		t.Error("a corrected fact came back as if forgotten")
	}

	if _, ok, _ := d.CorrectFact(old, "again", "you:", nil); ok {
		t.Error("a fact no longer believed was corrected")
	}
}

// A brain of step 2 (42 migrations) gains the two columns and keeps its record.
func TestABrainOf42MigrationsGainsTheDeedColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	whole := migrations

	t.Cleanup(func() { migrations = whole })

	migrations = whole[:42]

	old, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := old.sql().Exec(`INSERT INTO deeds (tool, summary, outcome, created_at) VALUES ('read_file', 'kept', 'done', '2026-12-01T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	old.Close()

	migrations = whole

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	deeds, err := db.Deeds(DeedFilter{})
	if err != nil || len(deeds) != 1 || deeds[0].Summary != "kept" || deeds[0].DecidedOn != "" || deeds[0].Touched != "" {
		t.Fatalf("%+v %v", deeds, err)
	}
}

/*
 * A fact its person forgot or corrected keeps why: a reading that retires
 * or replaces the facts of its document at the same moment does not write
 * over it (review of the facts per reading, pass 1, finding 3).
 */
func TestRetiringKeepsWhyAPersonRetiredAFact(t *testing.T) {
	d := open(t)

	forgotten, _ := d.AddFactFrom("document", "the old line", "reading:/docs/a.md", nil)
	newer, _ := d.AddFactFrom("document", "the new line", "reading:/docs/a.md", nil)

	if done, err := d.ForgetBelieved(forgotten); err != nil || !done {
		t.Fatal(done, err)
	}

	if err := d.Retire(forgotten, ReadAgainWhy+"/docs/a.md"); err != nil {
		t.Fatal(err)
	}

	if err := d.Supersede(forgotten, newer, ReadAgainWhy+"/docs/a.md"); err != nil {
		t.Fatal(err)
	}

	if got, _ := d.ForgottenWordings("reading:/docs/a.md"); len(got) != 1 {
		t.Fatalf("the forgetting was written over: %q", got)
	}

	if back, _ := d.BringBackForgotten(forgotten); !back {
		t.Error("Undo of the forgetting no longer works")
	}
}
