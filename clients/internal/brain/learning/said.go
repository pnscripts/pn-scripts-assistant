package learning

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Whether a document still says a line.
 *
 * Asked of the document and not of what was taken out of it: that is its
 * first few sentences (FactsPerDocument), so a new sentence at the top puts
 * the last of them out though it stands where it stood. And of the line
 * alone, not of the sentence around it, which names the file by its place: a
 * brain on a drive is at another place on another computer.
 */

// lineOf is what a document said in the line kept of it ("x.pdf, a PDF
// document at /path/x.pdf, says: ..."); false for any other sentence.
func lineOf(content string) (string, bool) {
	if !strings.Contains(content, ", says: ") {
		return content, false
	}

	m := aReading.FindStringSubmatch(strings.TrimSpace(content))
	if m == nil || m[len(m)-1] == "" {
		return content, false
	}

	return m[len(m)-1], true
}

// nothingInside is whether a sentence is the program's own, that there was
// nothing in a document to remember.
func nothingInside(content string) bool { return nothing.MatchString(strings.TrimSpace(content)) }

// sameSaid is whether two kept lines of one place say the same.
func sameSaid(a, b string) bool {
	a, _ = lineOf(a)
	b, _ = lineOf(b)

	return store.SameWording(a, b)
}

/*
 * sameWords is whether two memories say one thing and not only something
 * alike: the same words, in the same order, whatever the case, the spacing
 * and the full stops.
 *
 * To a model for meaning "costs 300 euro" and "costs 410 euro" are the same
 * to one part in a hundred, and so are "is included" and "is not included",
 * and Maria who pays Ivan and Ivan who pays Maria (seventh review,
 * 28.12.2026: a person's yes to a new price was thrown away as known). Which
 * words may differ is not listed here, because every such list lets one
 * through: two memories of one thing cost a glance, and one that was thrown
 * away is not to be had again. So a number written another way (1 200,
 * 1,200, 1200; 28.12.2026, 28 December) is another word too.
 */
func sameWords(a, b string) bool {
	a, _ = lineOf(a)
	b, _ = lineOf(b)

	return slices.Equal(wordsIn(a), wordsIn(b))
}

// between is what ends or joins sentences: with nothing of a word on one of
// its sides it says nothing by itself. "1.5", "28.12.2026" and "e-mail" are
// whole; "%", "€" and a minus before a number are kept.
const between = ".,;:!…\"'“”„‘’«»()[]{}-–—"

func wordsIn(text string) []string {
	var out []string

	for _, word := range strings.Fields(strings.ToLower(text)) {
		bare := strings.Trim(word, between)
		if bare == "" {
			continue
		}

		if at := strings.Index(word, bare); at > 0 && strings.ContainsAny(word[at-1:at], "-") || strings.HasSuffix(word[:at], "–") {
			bare = "-" + bare
		}

		out = append(out, bare)
	}

	return out
}

// itsOwnSentence is whether a memory is the program's own sentence about a
// file or a project: that it is there, or that it holds nothing. A folder
// kept in two places is still remembered once.
func itsOwnSentence(content string) bool {
	return nothingInside(content) || aThing.MatchString(strings.TrimSpace(content))
}

func flat(line string) string { return strings.ToLower(strings.Join(strings.Fields(line), " ")) }

// Text is all that a document said when it was opened, by its lines.
type Text struct {
	path  string
	lines map[string]bool

	// all is whether the whole of it was looked at, unsure that some of it
	// could not be.
	all, unsure bool
}

func textAt(path, text string) *Text {
	t := &Text{path: path, lines: map[string]bool{}}
	t.add(text)

	// Nothing came out, and nobody can say that nothing is in it.
	if text == "" && (largerThan(path, BiggestWorthOpening) || strings.EqualFold(filepath.Ext(path), ".pdf") && !HavePDFReader() || unknownLetters(path)) {
		t.unsure = true
	}

	return t
}

func largerThan(path string, most int64) bool {
	info, err := os.Stat(path)

	return err == nil && info.Size() > most
}

// unknownLetters is a text file that holds something and is in no encoding
// that is read here (an older Cyrillic one, say).
func unknownLetters(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt", ".md", ".markdown", ".rst", ".csv", ".log":
	default:
		return false
	}

	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, MostOfADocument))

	return err != nil || len(bytes.TrimSpace(asUTF8(raw))) > 0
}

/*
 * asUTF8 is a text that begins with the mark of UTF-16 (as Notepad and Excel
 * save it) in UTF-8, and one with the mark of UTF-8 without it; any other as
 * it is.
 */
func asUTF8(raw []byte) []byte {
	var order binary.ByteOrder

	switch {
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		return raw[3:]
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}):
		order = binary.LittleEndian
	case bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		order = binary.BigEndian
	default:
		return raw
	}

	units := make([]uint16, 0, len(raw)/2)
	for at := 2; at+1 < len(raw); at += 2 {
		units = append(units, order.Uint16(raw[at:]))
	}

	return []byte(string(utf16.Decode(units)))
}

func (t *Text) add(text string) {
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\f' }) {
		if line = flat(line); line != "" {
			t.lines[line] = true
		}
	}
}

/*
 * says is whether the document says the line kept in content. The learning
 * opens only the beginning of a long document, so before a line is said to
 * be gone the whole is read, once. Where the end of it cannot be read, a line
 * that is not found is taken to be there: nobody is told that a document no
 * longer says what may stand on its last page.
 */
func (t *Text) says(ctx context.Context, content string) bool {
	line, _ := lineOf(content)
	line = flat(line)

	if t.lines[line] {
		return true
	}

	if !t.all && !t.unsure {
		t.all = true

		whole, err := WholeTextOf(ctx, t.path)
		t.add(whole)

		// A table or a log is read from its beginning alone, by both.
		t.unsure = err != nil || whole == "" && largerThan(t.path, MostOfADocument)
	}

	return t.lines[line] || t.unsure
}

// StillSays is whether a document that was just read still says a line kept
// of it before; false when nothing of it was read.
func (o Observations) StillSays(ctx context.Context, content string) bool {
	for _, one := range o {
		if sameSaid(one.Content, content) || one.Of != nil && one.Of.says(ctx, content) {
			return true
		}
	}

	return false
}

// StillHolds is whether a document that was just read says a memory of it:
// the words it was made from, or, for one its person corrected, the
// correction, when the document was put right after them.
func (o Observations) StillHolds(ctx context.Context, f store.ReadingFact) bool {
	return f.Said != "" && o.StillSays(ctx, f.Said) ||
		strings.HasPrefix(f.Source, store.CorrectedFrom) && o.StillSays(ctx, f.Content)
}
