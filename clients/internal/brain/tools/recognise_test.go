package tools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The Documents screen's "Recognise" reads a scanned PDF page by page, the
// way read_document does, and gives the pages back to be kept.
func TestRecognisePagesGivesEachPage(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")

	fakeProgram(t, bin, "pdftoppm", `for last; do :; done; printf x > "$last-1.png"; printf x > "$last-2.png"`)
	fakeProgram(t, bin, "tesseract", `if [ "$1" = "--list-langs" ]; then printf 'eng\n'; exit 0; fi
echo "text of $(basename $1)"`)

	pdf := filepath.Join(t.TempDir(), "scan.pdf")
	_ = os.WriteFile(pdf, []byte("%PDF-1.4"), 0o600)

	pages, err := ReadDocument{}.RecognisePages(context.Background(), pdf)
	if err != nil {
		t.Fatal(err)
	}

	if len(pages) != 2 || pages[0] != "text of page-1.png" || pages[1] != "text of page-2.png" {
		t.Fatalf("%q", pages)
	}
}

// Nothing on the machine reads pictures: said as ErrNoReader, so the screen
// can say it in plain words.
func TestRecognisePagesWithNothingToReadThem(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")

	fakeProgram(t, bin, "pdftoppm", `for last; do :; done; printf x > "$last-1.png"`)

	pdf := filepath.Join(t.TempDir(), "scan.pdf")
	_ = os.WriteFile(pdf, []byte("%PDF-1.4"), 0o600)

	if _, err := (ReadDocument{}).RecognisePages(context.Background(), pdf); !errors.Is(err, ErrNoReader) {
		t.Fatalf("%v", err)
	}

	if _, err := (ReadDocument{}).RecognisePages(context.Background(), filepath.Join(t.TempDir(), "a.docx")); err == nil {
		t.Fatal("a document that is not a scan was recognised")
	}
}
