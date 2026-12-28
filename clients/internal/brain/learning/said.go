package learning

import (
	"context"
	"os"
	"path/filepath"
	"strings"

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
	if text == "" && (largerThan(path, BiggestWorthOpening) || strings.EqualFold(filepath.Ext(path), ".pdf") && !HavePDFReader()) {
		t.unsure = true
	}

	return t
}

func largerThan(path string, most int64) bool {
	info, err := os.Stat(path)

	return err == nil && info.Size() > most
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
