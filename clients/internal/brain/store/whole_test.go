package store

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Soak 12h-1 (522): a database still being copied is not all there, and
// Reopen leaves it alone, unwritten; whole, it is reopened.
func TestADatabaseStillBeingCopiedIsNotWhole(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "brain.sqlite")

	db, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for i := 0; i < 300; i++ {
		if _, err := db.NewConversation(fmt.Sprintf("conversation %d with something in it to take room", i)); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}

	whole, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	if err := Whole(file); err != nil {
		t.Fatalf("the database itself: %v", err)
	}

	half := len(whole) / 2
	half -= half % 4096

	for _, c := range []struct {
		name  string
		bytes []byte
	}{
		{"empty", nil},
		{"the first 50 bytes", whole[:50]},
		{"half, at a page", whole[:half]},
		{"half, inside a page", whole[:half+1000]},
		{"not a database", bytes.Repeat([]byte("x"), 8192)},
	} {
		other := filepath.Join(dir, "other.sqlite")
		if err := os.WriteFile(other, c.bytes, 0o600); err != nil {
			t.Fatal(err)
		}

		if err := Whole(other); !errors.Is(err, ErrNotWhole) {
			t.Errorf("%s: Whole %v, want not whole", c.name, err)
		}
	}

	// Reopen of a half copied file: refused, the file not touched.
	os.Remove(file + "-wal")
	os.Remove(file + "-shm")

	if err := os.Rename(file, file+".left"); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(file, whole[:half], 0o600); err != nil {
		t.Fatal(err)
	}

	if err := db.Reopen(); !errors.Is(err, ErrNotWhole) {
		t.Errorf("Reopen of a half copied file: %v, want not whole", err)
	}

	if now, _ := os.ReadFile(file); !bytes.Equal(now, whole[:half]) {
		t.Error("the half copied file was written into")
	}

	if err := os.WriteFile(file, whole, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := db.Reopen(); err != nil {
		t.Errorf("Reopen of the whole file: %v", err)
	}
}
