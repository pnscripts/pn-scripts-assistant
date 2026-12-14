package store

import (
	"path/filepath"
	"testing"
)

/*
 * Owner 14.12.2026: everything has its own number. A brain carries its
 * copy's number and how far it has been written (its generation), so a
 * copy made earlier is known to be behind, and both can be read without
 * opening the brain for writing.
 */
func TestABrainKnowsItsCopyAndHowFarItWasWritten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	db, _ := journaled(t, dir, mustKey(t))
	file := filepath.Join(dir, "brain.sqlite")

	first, err := db.Identity()
	if err != nil || len(first.Copy) != 32 || first.Generation != 0 {
		t.Fatalf("a new brain: %+v %v", first, err)
	}

	again, _ := db.Identity()
	if again.Copy != first.Copy {
		t.Error("the copy's number changed between two looks")
	}

	// Nothing new said: a settle raises nothing (no write every few minutes).
	if _, err := db.Settle(); err != nil {
		t.Fatal(err)
	}

	if id, _ := db.Identity(); id.Generation != 0 {
		t.Errorf("an idle settle raised the generation to %d", id.Generation)
	}

	conv, _ := db.NewConversation("One")
	db.AddMessage(conv, "user", "", "", "hello")

	if _, err := db.Settle(); err != nil {
		t.Fatal(err)
	}

	id, _ := db.Identity()
	if id.Generation != 1 {
		t.Fatalf("after a settle with something new: generation %d", id.Generation)
	}

	if got := db.Confirmed(); got != 1 {
		t.Errorf("confirmed generation %d, want 1", got)
	}

	// Read in place, without opening it for writing.
	look, err := IdentityOf(file)
	if err != nil || look != id {
		t.Errorf("read in place: %+v %v, want %+v", look, err, id)
	}

	// A new copy number for a copy the person keeps as its own.
	if err := db.NewCopy(); err != nil {
		t.Fatal(err)
	}

	if now, _ := db.Identity(); now.Copy == id.Copy || now.Generation != id.Generation {
		t.Errorf("a new copy: %+v (was %+v)", now, id)
	}
}

// A brain from before the numbers (no table yet when looked at in place).
func TestABrainFromBeforeTheNumbersReadsAsUnknown(t *testing.T) {
	if got, err := IdentityOf(filepath.Join(t.TempDir(), "none.sqlite")); err == nil || got.Copy != "" {
		t.Errorf("a missing file: %+v %v", got, err)
	}
}

// Review 6.3: a new copy number is in the brain's file itself at once
// (read in place, without the write-ahead file), not only in the
// write-ahead file a kill would leave unfolded.
func TestANewCopyNumberIsInTheFileAtOnce(t *testing.T) {
	file := filepath.Join(t.TempDir(), "brain.sqlite")

	db, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	first, _ := db.Identity()

	if look, _ := IdentityOf(file); look.Copy != first.Copy {
		t.Errorf("the first copy number is not in the file: %q, want %q", look.Copy, first.Copy)
	}

	if err := db.NewCopy(); err != nil {
		t.Fatal(err)
	}

	now, _ := db.Identity()

	if look, _ := IdentityOf(file); look.Copy != now.Copy {
		t.Errorf("the new copy number is not in the file: %q, want %q", look.Copy, now.Copy)
	}
}
