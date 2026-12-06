package learning

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The whole of a document, as it is in the file: past MostOfADocument, blank
// lines kept (line numbers count them), and records (.csv) left out.
func TestWholeTextOfReadsAllOfIt(t *testing.T) {
	dir := t.TempDir()

	long := strings.Repeat("Ред от дълъг договор за наем.\n\n\n", 4000) + "Последният член."

	path := filepath.Join(dir, "dogovor.txt")
	if err := os.WriteFile(path, []byte(long), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := WholeTextOf(context.Background(), path)
	if err != nil || got != long {
		t.Fatalf("%d of %d characters, %v", len(got), len(long), err)
	}

	if short, _ := TextOf(context.Background(), path); len(short) > MostOfADocument {
		t.Errorf("TextOf grew to %d", len(short))
	}

	csv := filepath.Join(dir, "rows.csv")
	_ = os.WriteFile(csv, []byte("a,b\n1,2\n"), 0o600)

	if got, err := WholeTextOf(context.Background(), csv); got != "" || err != nil {
		t.Errorf("%q %v", got, err)
	}
}

// A cap that falls inside a Cyrillic letter leaves the text readable.
func TestWholeRunesDropsACutLetter(t *testing.T) {
	raw := []byte("Договор")
	cut := raw[:len(raw)-1]

	if got := string(wholeRunes(cut)); got != "Догово" {
		t.Errorf("%q", got)
	}

	if got := string(wholeRunes(raw)); got != "Договор" {
		t.Errorf("%q", got)
	}
}
