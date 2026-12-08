package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * The Mail screen's store (interface 2.0 step 5): which message a draft
 * answers, and the files its owner attaches before Send, sealed, only to a
 * waiting draft, let go once it is sent or discarded.
 */

func TestMigration45IsTheMailScreens(t *testing.T) {
	if len(migrations) < 45 || !strings.Contains(migrations[44], "ALTER TABLE mail_drafts ADD COLUMN answers_key") ||
		!strings.Contains(migrations[44], "CREATE TABLE IF NOT EXISTS mail_draft_files") {
		t.Fatal("migration 45 is not the Mail screen's")
	}
}

func TestADraftKnowsTheMessageItAnswers(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	dr, err := d.AddDraftAnswering("anna@example.com", "Re: Offer", "Yes.", "Anna: Offer", "k1", "")
	if err != nil || dr.AnswersKey != "k1" {
		t.Fatalf("%+v %v", dr, err)
	}

	plain, _ := d.AddDraft("bob@example.com", "Hi", "Hi.", "", "")

	got, _ := d.Draft(dr.ID)
	other, _ := d.Draft(plain.ID)

	if got.AnswersKey != "k1" || other.AnswersKey != "" {
		t.Errorf("%+v %+v", got, other)
	}
}

func TestFilesGoOnlyWithAWaitingDraftAndAreSealed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	key := sealKey(t)

	d, err := OpenSealed(path, key)
	if err != nil {
		t.Fatal(err)
	}

	dr, _ := d.AddDraft("anna@example.com", "Re: Offer", "Attached.", "", "")

	f, err := d.AddDraftFile(dr.ID, "zzq-поръчка.pdf", "application/pdf", []byte("zzq-secret-bytes"))
	if err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{"", "../x.pdf", "a\nb.pdf"} {
		if _, err := d.AddDraftFile(dr.ID, bad, "", []byte("x")); err == nil {
			t.Errorf("%q was taken as a name", bad)
		}
	}

	files, _ := d.DraftFiles(dr.ID, true)
	if len(files) != 1 || files[0].ID != f.ID || files[0].Name != "zzq-поръчка.pdf" || string(files[0].Data) != "zzq-secret-bytes" {
		t.Fatalf("%+v", files)
	}

	if bare, _ := d.DraftFiles(dr.ID, false); len(bare) != 1 || bare[0].Data != nil || bare[0].Size != 16 {
		t.Errorf("%+v", bare)
	}

	d.Close()

	raw, _ := os.ReadFile(path)
	wal, _ := os.ReadFile(path + "-wal")

	if strings.Contains(string(raw)+string(wal), "zzq-") {
		t.Error("a file's name or bytes are readable on disk")
	}

	d, err = OpenSealed(path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	// Claimed for sending: no file comes or goes any more.
	if _, err := d.ClaimDraft(dr.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := d.AddDraftFile(dr.ID, "late.pdf", "", []byte("x")); !errors.Is(err, ErrNoDraft) {
		t.Errorf("a file joined a draft being sent: %v", err)
	}

	if err := d.RemoveDraftFile(dr.ID, f.ID); !errors.Is(err, ErrNoDraft) {
		t.Errorf("a file left a draft being sent: %v", err)
	}

	// Sent: the files are let go.
	if err := d.SentDraft(dr.ID, "ok"); err != nil {
		t.Fatal(err)
	}

	if left, _ := d.DraftFiles(dr.ID, false); len(left) != 0 {
		t.Errorf("files kept after sending: %+v", left)
	}
}

func TestADraftCarriesNoMoreThanAMessageCan(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	dr, _ := d.AddDraft("anna@example.com", "Re: Offer", "x", "", "")

	if _, err := d.AddDraftFile(dr.ID, "big.bin", "", make([]byte, MostDraftBytes)); err != nil {
		t.Fatal(err)
	}

	if _, err := d.AddDraftFile(dr.ID, "one-more.bin", "", []byte("x")); !errors.Is(err, ErrDraftTooHeavy) {
		t.Errorf("over the limit: %v", err)
	}

	other, _ := d.AddDraft("bob@example.com", "Hi", "x", "", "")
	for i := 0; i < MostDraftFiles; i++ {
		if _, err := d.AddDraftFile(other.ID, "f.txt", "", []byte("x")); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := d.AddDraftFile(other.ID, "f.txt", "", []byte("x")); !errors.Is(err, ErrDraftTooHeavy) {
		t.Errorf("an eleventh file: %v", err)
	}

	// Discarded: let go; removing from another draft's number does nothing.
	files, _ := d.DraftFiles(other.ID, false)
	if err := d.RemoveDraftFile(dr.ID, files[0].ID); !errors.Is(err, ErrNoDraft) {
		t.Errorf("a file removed through another draft: %v", err)
	}

	if err := d.SetDraftStatus(other.ID, DraftDiscarded, ""); err != nil {
		t.Fatal(err)
	}

	if left, _ := d.DraftFiles(other.ID, false); len(left) != 0 {
		t.Errorf("%d files kept after discarding", len(left))
	}
}

// A brain of 44 migrations gains the column and the table, its drafts kept.
func TestA44BrainGainsTheMailScreensColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	whole := migrations

	t.Cleanup(func() { migrations = whole })

	migrations = whole[:44]

	old, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	// As 1.5 and the 44th migration wrote it.
	res, err := old.sql().Exec(`INSERT INTO mail_drafts (to_addr, subject, body, answers, warning, status, created_at, updated_at)
		VALUES ('anna@example.com', 'Re: Offer', 'Kept.', '', '', 'waiting', '2026-12-01T10:00:00Z', '2026-12-01T10:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}

	id, _ := res.LastInsertId()
	dr := Draft{ID: id}

	old.Close()

	migrations = whole

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	got, err := d.Draft(dr.ID)
	if err != nil || got.Body != "Kept." || got.AnswersKey != "" {
		t.Fatalf("%+v %v", got, err)
	}

	if _, err := d.AddDraftFile(dr.ID, "a.pdf", "", []byte("x")); err != nil {
		t.Error(err)
	}
}
