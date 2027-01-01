package learning

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"pn-scripts-assistant/internal/brain/lowpriority"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

/*
 * Reading what is inside a document, rather than noting that it exists.
 *
 * The scanner lists documents: name, kind, when they changed. That was the
 * whole of it, and it is why a brain reporting 966 documents learned could not
 * answer a question about a single one of them. Knowing that a file called
 * cv.pdf exists is not knowing anything about somebody's work; it is knowing
 * the name of a thing that does.
 *
 * So the formats people actually keep things in are opened and read. Three
 * routes, in order of how much they can be trusted:
 *
 *   - Plain text and Markdown are read directly.
 *   - The office formats are zip archives of XML, so they are opened with the
 *     standard library and the tags stripped. No dependency, no parser to keep
 *     up to date, and it works on a machine with nothing else installed.
 *   - PDF needs a real parser, so it asks pdftotext and does without when that
 *     is missing rather than pretending.
 *
 * Everything here is read-only and stays on this machine. It reads somebody's
 * entire working life, and the one guarantee worth making about that is that
 * looking changes nothing.
 */

// MostOfADocument is how much of one file is read.
//
// Enough for a report, a note, a chapter; short of a novel or a database dump
// that happens to end in .txt. What is wanted from a document is what it is
// about, and the first pages of anything written by a person say that.
const MostOfADocument = 40_000

// BiggestWorthOpening skips files too large to be prose.
//
// A 200MB .txt is a log or an export, and the cost of reading it is real on a
// machine where the model is already waiting for the processor.
const BiggestWorthOpening = 25 << 20

// ReadingTimeout bounds one file, because an outside program is involved and a
// PDF can be pathological.
const ReadingTimeout = 30 * time.Second

/*
 * TextOf reads a document and returns what it says.
 *
 * An empty string with no error means "nothing readable here" — an image-only
 * PDF, an empty file, a format this cannot open — and callers treat that as a
 * document to leave alone rather than as a failure.
 */
func TextOf(ctx context.Context, path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}

	if !info.Mode().IsRegular() {
		return "", ErrNotAFile
	}

	if info.Size() > BiggestWorthOpening {
		return "", nil
	}

	ctx, cancel := context.WithTimeout(ctx, ReadingTimeout)
	defer cancel()

	return bounded(ctx, func() (string, error) { return textOf(ctx, path) })
}

func textOf(ctx context.Context, path string) (string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt", ".md", ".markdown", ".rst", ".csv", ".log":
		return plainText(path)

	case ".docx", ".dotx":
		return insideOffice(path, "word/document.xml")

	case ".odt", ".ods", ".odp":
		return insideOffice(path, "content.xml")

	case ".xlsx":
		return insideOffice(path, "xl/sharedStrings.xml")

	case ".pptx":
		return insidePresentation(path)

	case ".pdf":
		return fromPDF(ctx, path)
	}

	return "", nil
}

// CanRead reports whether a document's contents can be got at on this machine.
//
// Asked before promising anything, so the interface can say "PDFs need
// poppler-utils" rather than quietly learning nothing from half of them.
func CanRead(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt", ".md", ".markdown", ".rst", ".csv", ".log",
		".docx", ".dotx", ".odt", ".ods", ".odp", ".xlsx", ".pptx":
		return true

	case ".pdf":
		return HavePDFReader()
	}

	return false
}

// HavePDFReader reports whether pdftotext is on this machine.
func HavePDFReader() bool {
	_, err := exec.LookPath("pdftotext")

	return err == nil
}

// plainText reads a text file, up to the cap.
func plainText(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}

	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(bufio.NewReader(f), MostOfADocument))
	if err != nil {
		return "", err
	}

	/*
	 * Only if it is actually text.
	 *
	 * A .log or .csv can be anything, and a binary read as prose produces
	 * fragments that look like sentences and are not — which is worse than
	 * learning nothing, because it goes into memory looking like a fact.
	 */
	raw = asUTF8(raw)

	if !looksLikeText(raw) {
		return "", nil
	}

	return tidy(string(raw)), nil
}

/*
 * insideOffice pulls the text out of one entry of a zipped office document.
 *
 * docx, odt and their relatives are a zip archive containing XML. The text is
 * spread across a tree of formatting elements, so rather than model any of
 * that, the character data is taken and the tags dropped — which is exactly
 * what is wanted here and would be quite wrong for a converter.
 */
func insideOffice(path, entry string) (string, error) {
	return partIsFine(insideOfficeUpTo(path, entry, MostOfADocument))
}

// insideOfficeUpTo is insideOffice reading at most most bytes of text.
func insideOfficeUpTo(path, entry string, most int) (string, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}

	defer archive.Close()

	for _, file := range archive.File {
		if file.Name != entry {
			continue
		}

		inside, err := file.Open()
		if err != nil {
			return "", err
		}

		defer inside.Close()

		return charactersInUpTo(inside, most)
	}

	// A document with no such entry is not an error: an empty spreadsheet has
	// no shared strings, and a .odp may be laid out differently.
	return "", nil
}

/*
 * insidePresentation reads every slide of a pptx.
 *
 * A presentation keeps each slide in its own part, so unlike the others there
 * is no single entry holding the text.
 */
func insidePresentation(path string) (string, error) {
	return partIsFine(insidePresentationUpTo(path, MostOfADocument))
}

// insidePresentationUpTo is insidePresentation reading at most most bytes.
func insidePresentationUpTo(path string, most int) (string, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}

	defer archive.Close()

	var (
		said strings.Builder
		part error
	)

	for _, file := range archive.File {
		if !strings.HasPrefix(file.Name, "ppt/slides/slide") ||
			!strings.HasSuffix(file.Name, ".xml") {
			continue
		}

		inside, err := file.Open()
		if err != nil {
			part = PartError{Damaged: true}

			continue
		}

		text, err := charactersInUpTo(inside, most)

		inside.Close()

		if err != nil {
			part = err
		}

		if text == "" {
			continue
		}

		said.WriteString(text)
		said.WriteString("\n\n")

		if said.Len() > most {
			part = PartError{}

			break
		}
	}

	return tidy(said.String()), part
}

/*
 * charactersIn takes the character data out of an XML stream.
 *
 * Streamed rather than read whole, because the cap has to apply to the text
 * and not to the markup: a page of prose in a .docx can be a megabyte of XML,
 * and reading a fixed number of bytes of that would stop mid-document with
 * nothing to show for it.
 */
func charactersIn(from io.Reader) (string, error) {
	return partIsFine(charactersInUpTo(from, MostOfADocument))
}

// partIsFine is for knowing what a document is about: its beginning is
// enough, and so is what a damaged one still gives.
func partIsFine(text string, err error) (string, error) {
	if IsPart(err) {
		return text, nil
	}

	return text, err
}

/*
 * PartError is a document read only in part, returned with what was read:
 * it is damaged, or holds more than is read of one.
 */
type PartError struct{ Damaged bool }

func (p PartError) Error() string {
	if p.Damaged {
		return "the file is damaged and was read only up to the damage"
	}

	return "the document holds more text than is read of one"
}

// IsPart reports an error that came with a part of the text.
func IsPart(err error) bool {
	var part PartError

	return errors.As(err, &part)
}

// charactersInUpTo is charactersIn stopping after most bytes of text.
func charactersInUpTo(from io.Reader, most int) (string, error) {
	decoder := xml.NewDecoder(from)
	decoder.Strict = false

	var (
		out    strings.Builder
		spaced bool
		part   error
	)

	for {
		token, err := decoder.Token()
		if err != nil {
			if err == io.EOF {
				break
			}

			// What has been read so far is still worth having: a document that
			// is malformed halfway through is usually readable up to there.
			part = PartError{Damaged: true}

			break
		}

		switch t := token.(type) {
		case xml.CharData:
			if len(t) == 0 {
				continue
			}

			out.Write(t)

			spaced = false

		case xml.EndElement:
			/*
			 * A break between blocks, so words do not run together.
			 *
			 * Without this a document comes back as
			 * "TheProjectPlanRevisedTuesday" and nothing downstream can make
			 * sentences out of it.
			 */
			if !spaced && isBlockEnd(t.Name.Local) {
				out.WriteString("\n")

				spaced = true
			}
		}

		if out.Len() > most {
			part = PartError{}

			break
		}
	}

	return tidy(out.String()), part
}

// isBlockEnd names the elements that end a line in the office formats.
func isBlockEnd(name string) bool {
	switch name {
	case "p", "tab", "br", "tr", "h", "title", "text-box", "si":
		return true
	}

	return false
}

/*
 * fromPDF asks pdftotext, which is the only thing here that needs a program.
 *
 * A PDF is a page description rather than a document — the words are placed
 * rather than written in order — and a parser for it is a project of its own.
 * Missing, this returns nothing rather than a guess, and the interface says so
 * once instead of silently learning nothing from every PDF on the machine.
 */
func fromPDF(ctx context.Context, path string) (string, error) {
	if !HavePDFReader() {
		return "", nil
	}

	// -layout keeps columns apart; a two-column paper read without it
	// interleaves the columns line by line into nonsense. Below everything
	// else on the machine: nobody is waiting for this one.
	out, err := lowpriority.Output(exec.CommandContext(ctx, "pdftotext", "-layout", "-q",
		"-enc", "UTF-8", path, "-"))
	if err != nil {
		return "", fmt.Errorf("could not read %s: %w", filepath.Base(path), err)
	}

	if len(out) > MostOfADocument {
		out = out[:MostOfADocument]
	}

	return tidy(string(out)), nil
}

/*
 * looksLikeText decides whether a run of bytes is prose.
 *
 * Judged on what proportion is printable, and on there being no null bytes,
 * which no text file has and almost every binary does within its first page.
 */
func looksLikeText(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}

	if !utf8.Valid(raw) {
		return false
	}

	var printable int

	for _, r := range string(raw) {
		if r == 0 {
			return false
		}

		if unicode.IsPrint(r) || unicode.IsSpace(r) {
			printable++
		}
	}

	return float64(printable)/float64(utf8.RuneCount(raw)) > 0.9
}

/*
 * tidy collapses the whitespace a document extraction leaves behind.
 *
 * Office XML in particular produces runs of blank lines wherever formatting
 * elements ended, and everything downstream — the sentence splitter, the
 * prompts, the token count — is better off without them.
 */
func tidy(text string) string {
	var (
		out   strings.Builder
		blank int
	)

	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t\r")

		if strings.TrimSpace(line) == "" {
			blank++

			// One blank line between paragraphs, never four.
			if blank > 1 {
				continue
			}

			out.WriteString("\n")

			continue
		}

		blank = 0

		out.WriteString(line)
		out.WriteString("\n")
	}

	return strings.TrimSpace(out.String())
}

/*
 * FactsPerDocument is how many lines are taken out of one document.
 *
 * Four. The point is to know what a document is about, not to hold a copy of
 * it: a brain that has swallowed every sentence of nine hundred documents has
 * a worse memory than one that knows what four of them said, because
 * everything it recalls is buried under everything else it recalls.
 */
const FactsPerDocument = 4

// LeastWorthKeeping is how short a line can be and still say something.
//
// Headings, page numbers, "Page 3 of 12", a date on its own: all true, none
// worth remembering, and all of them shorter than this.
const LeastWorthKeeping = 45

// MostWorthKeeping cuts a line that is really a paragraph. What comes back
// from a PDF is often a whole column on one line.
const MostWorthKeeping = 320

// LeastWordsInAStatement separates a sentence from a form field.
//
// A person's name, a street, "Фактура № 2 / 2025": prose by every other test
// here, and meaningless once it is out of the form it was a line of.
const LeastWordsInAStatement = 6

/*
 * SeenInThisManyDocuments is where a line stops being a fact and becomes a
 * template.
 *
 * The same sentence, word for word, in three different files is not something
 * the third file says — it is boilerplate: a licence header, a mail template,
 * a VAT note at the foot of every invoice, the banner at the top of every page
 * of a manual. Each copy of it arrived as a separate thing to remember, and
 * three thousand of them arrived from one folder.
 */
const SeenInThisManyDocuments = 3

/*
 * FromDocumentContents turns what a document says into things to remember.
 *
 * Attributed rather than asserted. "The document cv.pdf says Alex led the
 * migration" is true whether or not he did; "Alex led the migration" is a
 * claim the brain has no business making on the strength of having read a file
 * somebody left on a disk. The distinction matters most for the documents
 * least likely to be the owner's own — a contract, a paper, somebody else's
 * report — and those are exactly the ones a listing cannot tell apart.
 */
func FromDocumentContents(d Document, text, owner string) (Observations, string) {
	said, _, why := fromContents(d, text)

	return said, why
}

// fromContents is FromDocumentContents, and apart from what it says for
// itself the lines it has in common with many others (boilerplate.go).
func fromContents(d Document, text string) (said, common Observations, why string) {
	// Dialogue from a film is not a memory, whatever the file is called.
	// See subtitles.go, which says at length why not.
	if LooksLikeSubtitles(text) {
		return nil, nil, ASubtitle
	}

	candidates := worthKeeping(text)
	repeated.readAgain(d.Path, text)

	says := func(line string) Observation {
		return Observation{Content: d.says(line), Source: d.Source()}
	}

	/*
	 * The whole document is judged before any of it is kept.
	 *
	 * Line by line was not enough. An invoice is a form, and the top of a form
	 * is the header block: the two companies, the two addresses, the two
	 * signatories, the column headings. Dropping those one at a time still
	 * left the odd line of each invoice getting through, and 2,300 invoices
	 * make a queue out of the odd line.
	 *
	 * So the question is asked of the file rather than the sentence: if most
	 * of what this document offers has already been read in other documents,
	 * this is a form and there is nothing in it that is about its own subject.
	 * Nothing is taken, and it is marked read so it is not opened again.
	 *
	 * Every line is counted, including the ones past the four that would have
	 * been kept — the judgement is about what the document is, so it wants all
	 * the evidence rather than the first of it.
	 */
	var fresh []string

	var known int

	for _, line := range candidates {
		// The same sentence in a fourth document is a template. See
		// boilerplate.go — it has to be asked here, while the line is still a
		// line and not yet wrapped in a path that makes every copy unique.
		if repeated.boilerplate(line, d.Path) {
			known++

			// As many as would have been kept: those are the ones the
			// others were remembered by.
			if len(common) < FactsPerDocument {
				one := says(line)
				one.Common = true
				common = append(common, one)
			}

			continue
		}

		fresh = append(fresh, line)
	}

	if mostlyKnownAlready(known, len(candidates)) {
		return nil, common, ATemplate
	}

	for _, line := range fresh {
		said = append(said, says(line))

		if len(said) == FactsPerDocument {
			break
		}
	}

	if len(said) == 0 {
		return nil, common, NoProse
	}

	return said, common, ""
}

// says is a line of the document as it is remembered.
func (d Document) says(line string) string {
	return fmt.Sprintf("%s, a %s document at %s, says: %s", d.Name, d.Kind, d.Path, line)
}

/*
 * mostlyKnownAlready decides that a document is a form rather than writing.
 *
 * More than half. A note that happens to quote a line from another note is not
 * a form, and a form is not a form because of one shared line — but a file
 * where the majority of everything worth reading has already been read
 * elsewhere is a rendering of a template, and what varies between copies of it
 * is figures and dates rather than anything it is about.
 */
func mostlyKnownAlready(known, all int) bool {
	return all > 0 && known*2 > all
}

/*
 * worthKeeping picks the lines of a document that carry something.
 *
 * From the opening, because that is where anything written by a person says
 * what it is: the first paragraph of a report, the summary on a CV, the
 * problem statement in a proposal. Deeper in is detail that means nothing
 * without the rest of the document around it.
 */
func worthKeeping(text string) []string {
	var out []string

	for _, line := range strings.Split(text, "\n") {
		line = strings.Join(strings.Fields(line), " ")

		/*
		 * Counted in characters, not bytes.
		 *
		 * len() on a Go string is bytes, and Cyrillic is two bytes a letter —
		 * so for everything the owner writes in Bulgarian the floor of 45 was
		 * really 22 and the ceiling of 320 was really 160. Short fragments got
		 * through and whole sentences were cut, on exactly the documents this
		 * was most likely to be reading. "Иван Христофоров Георгиев" is 25
		 * letters and reached his review queue as a thing worth remembering.
		 */
		length := utf8.RuneCountInString(line)

		if length < LeastWorthKeeping || length > MostWorthKeeping {
			continue
		}

		// Mostly numbers and punctuation is a table row, a reference list, or
		// a page of figures — true, and unreadable out of context.
		if !mostlyWords(line) {
			continue
		}

		/*
		 * A statement, not a label or a name.
		 *
		 * A form's header line — a name, an address, "Фактура № 2 / 2025" — is
		 * prose by every test above and says nothing that survives being taken
		 * out of the form. Six words is the cheapest thing that separates a
		 * sentence from a field.
		 */
		if len(strings.Fields(line)) < LeastWordsInAStatement {
			continue
		}

		out = append(out, line)

		// A little beyond what is wanted, so the caller has something to
		// choose from if it ever wants to.
		if len(out) >= FactsPerDocument*2 {
			break
		}
	}

	return out
}

// mostlyWords reports whether a line is prose rather than a table row.
func mostlyWords(line string) bool {
	var letters int

	for _, r := range line {
		if unicode.IsLetter(r) {
			letters++
		}
	}

	return float64(letters)/float64(utf8.RuneCountInString(line)) > 0.6
}

// KindOf names a document's format the way the scanner does, so a document
// built from a path alone describes itself the same way.
func KindOf(path string) string {
	if kind, known := documentKinds[strings.ToLower(filepath.Ext(path))]; known {
		return kind
	}

	return "document"
}

// ReadingSource marks the contents of a document, as distinct from the fact
// that it exists.
//
// Two sources for one file, on purpose. A document listed last week is known
// under "document:" and would never be looked at again — so the nine hundred
// already on this machine would stay unread forever, and the reading would
// only ever apply to files that arrived after it was written. Under its own
// source, each of them comes up exactly once more.
func ReadingSource(path string) string { return "reading:" + Portable(path) }

/*
 * ContentsWanted marks the documents whose insides are still to be read.
 *
 * Placeholders rather than the contents themselves: this runs during the scan,
 * which is meant to be names and nothing else, and opening nine hundred files
 * to find out they were all read last week is the cost the whole shape of this
 * exists to avoid. Only the extension is looked at here.
 */
func ContentsWanted(docs []Document) Observations {
	var out Observations

	for _, d := range docs {
		if !CanRead(d.Path) {
			continue
		}

		// With how it is on the disk, or one that changed would never be
		// opened again (store/changed.go).
		out = append(out, Observation{Source: ReadingSource(d.Path), Changed: d.changed(), Size: d.Size})
	}

	return out
}

// WantsReading reports whether an observation is one of those placeholders,
// and the file it stands for.
func WantsReading(o Observation) (string, bool) {
	if o.Content != "" {
		return "", false
	}

	path, ok := strings.CutPrefix(o.Source, "reading:")

	return Resolve(path), ok
}

/*
 * NothingInside records that a document was opened and had no text in it.
 *
 * Worth storing rather than silently skipping, for two reasons. It stops the
 * file being opened again on every pass forever, which is what dropping it
 * would mean. And it is the answer to a real question — "why do you not know
 * what is in my CV" — where the answer is that the CV is a photograph of a
 * page and nothing here can read it.
 */
func NothingInside(path, owner, why string) Observation {
	if owner == "" {
		owner = "The owner"
	}

	return Observation{
		Content: fmt.Sprintf("%s has a %s at %s and there is nothing in it worth "+
			"remembering: %s.", owner, KindOf(path), path, why),
		Source: ReadingSource(path),
	}
}

// asRead is an observation with its document, and how that was on the disk.
func asRead(o, wanted Observation) Observation {
	o.Changed, o.Size, o.Of = wanted.Changed, wanted.Size, wanted.Of

	return o
}

// NoText and NoProse are the two reasons a document that opened fine still
// taught the brain nothing.
const (
	NoText  = "it holds no readable text, most likely a scan or an image"
	NoProse = "what it holds is headings, figures or fragments rather than sentences"

	/*
	 * ATemplate is the third way a document that opened fine says nothing.
	 *
	 * Distinct from the other two and worth its own sentence, because it is
	 * the only one that is not about this file at all: everything in it has
	 * been read in other files, so it is one rendering of a form. The reason
	 * is stored where a person can read it, and "there was nothing in it" over
	 * an invoice they can see with their own eyes is the kind of answer that
	 * makes somebody stop trusting the rest.
	 */
	ATemplate = "everything in it also appears in other documents, so it is a " +
		"form or a template rather than something written about itself"

	// ASubtitle is a film's dialogue: true, and about a story rather than
	// about the person whose disk it is on. See subtitles.go.
	ASubtitle = "it is the subtitles of a film, which is dialogue from a story " +
		"rather than anything about you"
)

/*
 * withContents opens each document and adds what it says to what is known
 * about it.
 *
 * The listing stays: "there is a PDF called this, here, changed then" is worth
 * knowing on its own and is the only thing available for a format nothing can
 * open. What is added is a few lines of what it actually says.
 *
 * A document that cannot be read, or that turns out to be a binary with a
 * misleading name, simply contributes nothing further — never an error, since
 * a folder of photographs is not a fault.
 */
func ReadContents(ctx context.Context, observations Observations, owner string) Observations {
	out := make(Observations, 0, len(observations))

	for _, o := range observations {
		path, wants := WantsReading(o)

		if !wants {
			out = append(out, o)

			continue
		}

		if err := ctx.Err(); err != nil {
			return out
		}

		/*
		 * The placeholder is replaced by what the document says, or dropped.
		 *
		 * Dropped rather than recorded empty, so a file that could not be
		 * opened this time — a drive being unplugged mid-pass, a document
		 * somebody has open and locked — comes round again rather than being
		 * marked read forever on the strength of one failure.
		 */
		text, err := TextOf(ctx, path)

		/*
		 * An error means try again; empty means there was nothing in it.
		 *
		 * The two look the same and are not. A file that would not open — a
		 * drive unplugged mid-pass, a document somebody has locked — comes
		 * round again. A file that opened and held no text is a scan, or a
		 * spreadsheet of numbers, and asking again next week would mean
		 * opening it forever.
		 */
		if err != nil {
			continue
		}

		o.Of = textAt(path, text)

		if text == "" {
			out = append(out, asRead(NothingInside(path, owner, NoText), o))

			continue
		}

		repeated.deleted(path, worthKeeping(text))

		said, common, why := fromContents(Document{
			Name: filepath.Base(path),
			Path: path,
			Kind: KindOf(path),
		}, text)

		/*
		 * Opened, read, and nothing in it worth keeping.
		 *
		 * A page of headings, a spreadsheet of figures, a two-line note, or a
		 * form whose every line has been read in other copies of it. That has
		 * to be recorded as well, or the file is opened again on every pass
		 * for the rest of the machine's life — and the reason is recorded with
		 * it, because "nothing in it" written about an invoice somebody can
		 * see with their own eyes is the kind of answer that makes them stop
		 * trusting the rest.
		 */
		if len(said) == 0 {
			said = Observations{NothingInside(path, owner, why)}
		}

		for i := range common {
			common[i].Source = ReadingSource(path)
			common[i] = asRead(common[i], o)
		}

		for i := range said {
			// Filed under the reading rather than the listing, so this
			// document is not opened again next week.
			said[i].Source = ReadingSource(path)
			said[i] = asRead(said[i], o)
		}

		// What it says for itself first: the reading is known by that.
		out = append(append(out, said...), common...)
	}

	return out
}
