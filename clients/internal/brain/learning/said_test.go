package learning

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Whether a document still says a line is asked of the whole of it, of the
// line and not of where the file is, and not answered where it cannot be.
func TestWhetherADocumentStillSaysALine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lease.txt")
	if err := os.WriteFile(path, []byte("The rent of the office is 900 euro a month.\n\nThe  lease ends on the last day of May.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	said := ReadContents(context.Background(), ContentsWanted([]Document{{Path: path, Name: "lease.txt", Kind: "text"}}), "Alex")
	kept := func(line string) string { return "lease.txt, a text document at /elsewhere/lease.txt, says: " + line }

	for line, want := range map[string]bool{
		"The rent of the office is 900 euro a month.": true,
		"The lease ends on the last day of May.":      true,
		"The lease ends on the last day of June.":     false,
		"The rent of the office is 90":                false,
	} {
		if got := said.StillSays(context.Background(), kept(line)); got != want {
			t.Errorf("%q: %v", line, got)
		}
	}

	// Larger than is opened at all: nobody says what is not in it.
	big := filepath.Join(t.TempDir(), "big.txt")
	if err := os.WriteFile(big, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Truncate(big, BiggestWorthOpening+1); err != nil {
		t.Fatal(err)
	}

	said = ReadContents(context.Background(), ContentsWanted([]Document{{Path: big, Name: "big.txt", Kind: "text"}}), "Alex")
	if len(said) != 1 || !said.StillSays(context.Background(), kept("The rent of the office is 900 euro a month.")) {
		t.Errorf("a file too large to open is said to say nothing: %+v", said)
	}
}

// A document read again because it changed does not make a form of its lines:
// two that are edited in turn are still two.
func TestADocumentReadAgainIsCountedOnce(t *testing.T) {
	s := &seenLines{in: map[string]int{}, from: map[string][]string{}}

	for range 5 {
		for _, document := range []string{"/a.txt", "/b.txt"} {
			if s.boilerplate("The boiler is serviced every autumn.", document) {
				t.Fatal("two documents read again and again are taken for a form")
			}
		}
	}

	s.boilerplate("The boiler is serviced every autumn.", "/c.txt")

	if !s.boilerplate("The boiler is serviced every autumn.", "/d.txt") {
		t.Error("the fourth document is not")
	}
}
