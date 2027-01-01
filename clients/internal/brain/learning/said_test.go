package learning

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// A document that no longer says a line, or that was deleted, is not one of
// the many that say it: once a form's, a line is not that for good.
func TestALineIsAFormsOnlyWhileManySayIt(t *testing.T) {
	repeated.Forget()
	t.Cleanup(repeated.Forget)

	const line = "The rent of the boat house is 900 euro a month this year."

	folder := t.TempDir()

	read := func(name, text string) (said, common int) {
		t.Helper()

		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		for _, o := range ReadContents(context.Background(), ContentsWanted([]Document{{Path: path, Name: name, Kind: "text"}}), "Alex") {
			switch got, _ := lineOf(o.Content); {
			case o.Source != ReadingSource(path) || o.Of == nil:
				t.Errorf("%q is not filed under its document", o.Content)
			case o.Common:
				common++
			case got == line:
				said++
			}
		}

		return said, common
	}

	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if said, common := read(name, line); said != 1 || common != 0 {
			t.Fatalf("%s: said %d, common %d", name, said, common)
		}
	}

	for range 2 {
		if said, common := read("d.txt", line); said != 0 || common != 1 {
			t.Fatalf("the fourth: said %d, common %d", said, common)
		}
	}

	read("a.txt", "The boat house is empty from the first of May until autumn.")

	if said, common := read("d.txt", line); said != 1 || common != 0 {
		t.Errorf("with one that dropped it: said %d, common %d", said, common)
	}

	if said, common := read("e.txt", line); said != 0 || common != 1 {
		t.Fatalf("four say it again: said %d, common %d", said, common)
	}

	if err := os.Remove(filepath.Join(folder, "b.txt")); err != nil {
		t.Fatal(err)
	}

	if said, common := read("e.txt", line); said != 1 || common != 0 {
		t.Errorf("with one that was deleted: said %d, common %d", said, common)
	}
}

/*
 * A line that many documents say is a form's as long as four of them are
 * there and say it: not less so when old ones are archived, or when one of
 * them gets a new sentence on top and the line is no longer among its first
 * (eleventh review, 01.01.2027).
 */
func TestAFormIsStillOneWhenOldOnesAreArchivedOrGrow(t *testing.T) {
	form := []string{
		"The goods stay the property of the supplier until they are paid for in full.",
		"Payment is due within fourteen days of the date of this invoice, to the account below.",
		"Complaints are taken in writing within seven days of the day of delivery.",
	}

	for name, change := range map[string]func(t *testing.T, read func(int, ...string) int, path func(int) string){
		"two archived": func(t *testing.T, _ func(int, ...string) int, path func(int) string) {
			for i := range 2 {
				if err := os.Remove(path(i)); err != nil {
					t.Fatal(err)
				}
			}
		},
		"two with more on top": func(_ *testing.T, read func(int, ...string) int, _ func(int) string) {
			for i := range 2 {
				var more []string
				for n := range FactsPerDocument * 2 {
					more = append(more, fmt.Sprintf("Note %d of invoice %d says what was done on that day of the month.", n, i))
				}

				read(i, more...)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			repeated.Forget()
			t.Cleanup(repeated.Forget)

			folder := t.TempDir()
			path := func(i int) string { return filepath.Join(folder, fmt.Sprintf("invoice %d.txt", i)) }

			// How many lines of it are its own.
			read := func(i int, top ...string) int {
				t.Helper()

				lines := append(slices.Clone(top), fmt.Sprintf("Invoice number %d is for the repair of the roof of house %d.", i, i))
				if err := os.WriteFile(path(i), []byte(strings.Join(append(lines, form...), "\n")+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}

				own := 0

				for _, o := range ReadContents(context.Background(), ContentsWanted([]Document{{Path: path(i), Name: filepath.Base(path(i)), Kind: "text"}}), "Alex") {
					if !o.Common && !nothingInside(o.Content) {
						own++
					}
				}

				return own
			}

			for i := range 6 {
				if own := read(i); i < SeenInThisManyDocuments && own != 4 || i >= SeenInThisManyDocuments && own != 0 {
					t.Fatalf("invoice %d: %d lines of its own", i, own)
				}
			}

			change(t, read, path)

			if own := read(6); own != 0 {
				t.Errorf("the next invoice: %d lines of its own", own)
			}
		})
	}
}
