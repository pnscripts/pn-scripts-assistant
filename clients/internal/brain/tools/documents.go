package tools

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/exe"
	"pn-scripts-assistant/internal/brain/passages"
)

/*
 * Reading the documents people actually have.
 *
 * read_file handles text and gives back mush for anything else: a .docx opened
 * as text is a zip header followed by compressed bytes, and the model dutifully
 * tries to make sense of it. Most of what somebody wants read to them is a PDF,
 * a Word file or a spreadsheet.
 *
 * Word and spreadsheet files are zip archives full of XML, so they are read
 * here directly with the standard library and no dependency at all. PDF is a
 * real format with a real parser behind it, so that one is handed to pdftotext
 * — and when it is not installed, the tool says exactly that instead of
 * returning something that looks like a failure of comprehension.
 */

// MostPassages is how many passages answer a question about a document.
const MostPassages = 5

// ReadDocument extracts the text of a document, or of a scan or a photo.
type ReadDocument struct {
	// OllamaURL is where a local model that can see is served, for scans
	// Tesseract cannot read or a machine without it. Empty: Tesseract only.
	OllamaURL string

	// Learned searches every document the assistant has learned from (the
	// passage index, package docindex) for a question, when no path is
	// given. Nil: there is no index to search.
	Learned func(ctx context.Context, question string) (string, error)

	// Source is a numbered source of the conversation a call is made in,
	// and Named the full path of a document it was shown by name alone.
	// Nil: neither is known here.
	Source func(ctx context.Context, n int) (cite.Source, bool)
	Named  func(ctx context.Context, name string) string
}

func (ReadDocument) Name() string { return "read_document" }

func (ReadDocument) Description() string {
	return "Read the text of a PDF, Word document (.docx), OpenDocument file (.odt, .ods, .odp), " +
		"spreadsheet (.xlsx, read as rows with tabs between cells) or presentation, and the text in " +
		"a scan or a photo (.png, .jpg, .tif and scanned PDFs, read on this machine). Use this rather " +
		"than read_file for anything that is not plain text. To find what a document says about " +
		"something, give a question: you get only the passages that answer it, best first, each with " +
		"its page, from the whole document however long. To find something in all the documents you have " +
		"learned from, give the question and no path: you get the passages that answer it with their file " +
		"and page. Cite each passage you use by its source number."
}

func (ReadDocument) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "Absolute path to the document. Leave out, with a question, to search every learned document."},
			"question": {"type": "string", "description": "What to find in it, in the words of the question. Leave out to read the whole document."}
		}
	}`)
}

func (ReadDocument) Risk() Risk { return Safe }

func (x ReadDocument) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (ReadDocument) SummarizeIn(raw json.RawMessage, lang string) string {
	var a struct {
		Path     string `json:"path"`
		Question string `json:"question"`
	}

	_ = json.Unmarshal(raw, &a)

	if q := strings.TrimSpace(a.Question); q != "" && strings.TrimSpace(a.Path) == "" {
		return Say(lang, "Search the learned documents for: ", "Търсене в научените документи: ") + q
	}

	if q := strings.TrimSpace(a.Question); q != "" {
		return Say(lang, "Search the document ", "Търсене в документа ") + a.Path +
			Say(lang, " for: ", ": ") + q
	}

	return Say(lang, "Read the document ", "Прочитане на документа ") + a.Path
}

func (t ReadDocument) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a readingArgs

	if err := someArgsOf(raw, &a); err != nil {
		return "", err
	}

	// Tidied by the loop already; again here for whoever calls without it.
	a = t.tidied(ctx, a)

	if a.Path == "" {
		question := a.Question

		switch {
		case question == "":
			return "", fmt.Errorf("give the path of a document, or a question to search the learned documents. %s", nextReading)
		case t.Learned == nil:
			return "", fmt.Errorf("there are no learned documents to search; give the path of a document")
		}

		return t.Learned(ctx, question)
	}

	if err := GuardSensitive(ctx, a.Path); err != nil {
		return "", err
	}

	if err := t.notAPath(ctx, a.Path); err != nil {
		return "", err
	}

	if !filepath.IsAbs(a.Path) {
		return "", fmt.Errorf("give an absolute path, not %q. %s", a.Path, nextReading)
	}

	doc, err := t.textOf(ctx, a.Path)
	if err != nil {
		return "", err
	}

	if question := strings.TrimSpace(a.Question); question != "" {
		return passagesFor(filepath.Base(a.Path), doc, question), nil
	}

	return doc.readOut(), nil
}

// readOut is the document as it is given whole: to a length, and with what
// was not read of it said last, where it is not cut off.
func (d document) readOut() string {
	text := cut(d.whole())

	if d.part != "" {
		text += "\n\n" + d.part
	}

	return text
}

// document is what a document says, as it was read.
type document struct {
	// note is said before the text: a scan's warning that recognised text
	// can be wrong.
	note string

	// text is what was read, as the reader gave it: a PDF's pages each end
	// with a form feed, blank lines and all, so pages and lines can be
	// counted as they are in the file.
	text string

	// pages are a scanned PDF's pages, each read from its picture.
	pages []string

	scan bool

	// part is why only some of it was read, or nothing (tooLong, damaged).
	part string
}

// whole is the document as it is read out whole.
func (d document) whole() string {
	if !d.scan {
		return strings.TrimSpace(collapse(d.text))
	}

	if d.pages == nil {
		return d.note + d.text
	}

	var b strings.Builder

	b.WriteString(d.note)

	for i, page := range d.pages {
		fmt.Fprintf(&b, "--- page %d ---\n%s\n", i+1, page)
	}

	return b.String()
}

// paged is the document as it is searched: a page of a PDF, scanned or not,
// ends with a form feed, so every passage can say its page.
func (d document) paged() string {
	if d.pages != nil {
		return strings.Join(d.pages, "\f") + "\f"
	}

	return d.text
}

/*
 * passagesFor is a document's passages that answer a question, as the model
 * reads them: what was searched, how much of it, then each passage with its
 * place.
 *
 * The whole text is searched, never the part cut for reading out: a clause on
 * page forty is exactly what somebody asking a question is after.
 *
 * The file's name is written quoted: a name is the one part of this that
 * somebody else chose, and quoted, no line of it can stand as a passage.
 */
func passagesFor(name string, doc document, question string) string {
	var b strings.Builder

	b.WriteString(doc.note)

	if doc.part != "" {
		b.WriteString(doc.part + "\n\n")
	}

	if len(passages.Terms(question)) == 0 {
		fmt.Fprintf(&b, "The question has no words to search for in %q, only words every sentence has. "+
			"Ask with the words the document would use, or read it without a question.", name)

		return b.String()
	}

	all := passages.Split(doc.paged())
	hits := passages.Best(all, question, MostPassages)

	if len(hits) == 0 {
		fmt.Fprintf(&b, "No passage of %q (%d passages) holds the words of the question. "+
			"Ask again with the words the document would use, or read it without a question.", name, len(all))

		return b.String()
	}

	fmt.Fprintf(&b, "Passages of %q that best match the question, best first (%d of its %d passages).\n\n",
		name, len(hits), len(all))

	for _, h := range hits {
		b.WriteString(passages.Block(h.Passage))
		b.WriteString("\n")
	}

	return b.String()
}

// textOf is everything a document says, however long.
func (t ReadDocument) textOf(ctx context.Context, path string) (document, error) {
	var (
		text, part string
		err        error
	)

	ext := strings.ToLower(filepath.Ext(path))

	if pictureKinds[ext] {
		return t.scanned(ctx, path)
	}

	switch ext {
	case ".pdf":
		text, err = pdfText(ctx, path)

		// A PDF with no text layer is pictures of pages: a scan.
		if err == nil && letters(text) < 20 {
			return t.scannedPDF(ctx, path)
		}
	case ".docx":
		text, part, err = officeText(path, "word/document.xml")
	case ".xlsx":
		text, part, err = spreadsheetText(path)
	case ".pptx":
		text, part, err = officeText(path, "ppt/slides/")
	case ".odt", ".ods", ".odp":
		text, part, err = officeText(path, "content.xml")
	case ".doc", ".xls", ".ppt", ".rtf":
		text, err = convertedText(ctx, path)
	default: // readsAsDocument lists these for read_file.
		return document{}, fmt.Errorf(
			"%s is not a document format this reads; for plain text use read_file",
			filepath.Ext(path))
	}

	if err != nil {
		return document{}, err
	}

	if strings.TrimSpace(collapse(text)) == "" {
		return document{}, fmt.Errorf("%s has no text in it that could be read; it may be "+
			"scanned pictures rather than text", path)
	}

	if part != "" {
		partlyOf(ctx)(Partly{Path: path, Damaged: part == damaged})
	}

	return document{text: text, part: part}, nil
}

// Partly is a file that was read only in part.
type Partly struct {
	Path    string
	Damaged bool // else it holds more than is read of one file
}

type partlyKey struct{}

// WithPartly has whatever is read only in part told to say: the answer
// then says so, whatever the model makes of it.
func WithPartly(ctx context.Context, say func(Partly)) context.Context {
	return context.WithValue(ctx, partlyKey{}, say)
}

func partlyOf(ctx context.Context) func(Partly) {
	if say, ok := ctx.Value(partlyKey{}).(func(Partly)); ok && say != nil {
		return say
	}

	return func(Partly) {}
}

// SaidPartly tells of a document of the index that was read only in part.
func SaidPartly(ctx context.Context, p Partly) { partlyOf(ctx)(p) }

// readsAsDocument reports a file whose text is not its bytes, and which
// textOf reads.
func readsAsDocument(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))

	switch ext {
	case ".pdf", ".docx", ".xlsx", ".pptx", ".odt", ".ods", ".odp", ".doc", ".xls", ".ppt", ".rtf":
		return true
	}

	return pictureKinds[ext]
}

// cut keeps a document's text to what the model is given, at a character
// boundary.
func cut(text string) string {
	if len(text) <= MaxReadBytes {
		return text
	}

	end := MaxReadBytes
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}

	return text[:end] + "\n\n[truncated]"
}

// pdfText hands the file to pdftotext.
func pdfText(ctx context.Context, path string) (string, error) {
	tool, found := exe.Look("pdftotext")
	if !found {
		return convertedText(ctx, path)
	}

	// -layout keeps columns and tables roughly where they were, which is the
	// difference between a readable table and its cells in one long line.
	out, err := exec.CommandContext(ctx, tool, "-layout", path, "-").Output()
	if err != nil {
		return "", fmt.Errorf("could not read the PDF %s: %w", path, err)
	}

	return string(out), nil
}

/*
 * convertedText is the fallback for the older formats.
 *
 * LibreOffice can read all of them, and is on most desktops already. It is
 * slow — seconds, and it wants a writable profile directory — so it is only
 * reached for the formats nothing else here handles.
 */
func convertedText(ctx context.Context, path string) (string, error) {
	tool, found := exe.Look("soffice", "libreoffice")
	if !found {
		return "", fmt.Errorf(
			"reading %s needs pdftotext or libreoffice, and neither is installed",
			filepath.Base(path))
	}

	dir, err := tempDir("pn-scripts-assistant-doc")
	if err != nil {
		return "", err
	}

	defer removeAll(dir)

	cmd := exec.CommandContext(ctx, tool,
		"--headless", "-env:UserInstallation=file://"+dir,
		"--convert-to", "txt:Text", "--outdir", dir, path)

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("could not convert %s: %w", filepath.Base(path), err)
	}

	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + ".txt"

	body, err := readFileAt(filepath.Join(dir, name))
	if err != nil {
		return "", fmt.Errorf("converted %s but could not read the result: %w",
			filepath.Base(path), err)
	}

	return body, nil
}

/*
 * officeText reads the XML inside a Word, Excel or PowerPoint file.
 *
 * These are zip archives, so the standard library is the whole implementation.
 * Only the character data is kept: the markup around it describes fonts and
 * revision history, which is not what anybody asked to have read to them.
 */
func officeText(path, want string) (text, part string, err error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return "", "", fmt.Errorf("cannot open %s: %w", path, err)
	}

	defer archive.Close()

	var (
		b    strings.Builder
		left = &unpacking{left: mostUnpacked}
	)

	for _, f := range archive.File {
		if !strings.HasPrefix(f.Name, want) {
			continue
		}

		body, err := f.Open()
		if err != nil {
			part = damaged

			continue
		}

		left.from = body
		err = charData(left, &b)

		body.Close()
		b.WriteString("\n")

		if errors.Is(err, errTooLarge) {
			part = tooLong

			break
		}

		if err != nil {
			part = damaged
		}
	}

	// A spreadsheet with no shared strings is one whose cells are all numbers
	// or all inline; the sheets themselves still have them.
	if part == "" && strings.TrimSpace(b.String()) == "" && strings.HasPrefix(want, "xl/") {
		return officeText(path, "xl/worksheets/")
	}

	if part != "" && strings.TrimSpace(b.String()) == "" {
		if part == damaged {
			return "", "", fmt.Errorf("%s is damaged, and none of its text could be read", path)
		}

		return "", "", fmt.Errorf("%s cannot be read here: %w", path, errTooLarge)
	}

	return b.String(), part, nil
}

/*
 * A file of 300 KB can unpack to gigabytes, by accident or on purpose, so
 * what is unpacked of one document and the text kept of it are both bounded.
 * What was read up to there is kept, and it is said that there is more.
 *
 * Measured (27.12.2026): 30 MB of text took 5 seconds and at most 133 MB of
 * memory, a table of 99 000 long rows 117 MB. Of the 8 MB it was before, an
 * export of 90 000 rows was already too much.
 */
const (
	mostUnpacked = 160 << 20
	mostText     = 32 << 20
	mostInOne    = 8 << 20 // between two tags

	tooLong = "[Only the first part of this document was read: it holds more text than this program reads of one file. " +
		"What is not found here may stand in the rest, so say that the document was not read whole.]"
	damaged = "[This file is damaged and was read only in part, up to the damage. " +
		"What is not found here may stand in the part that is lost, so say that the document was not read whole.]"
)

var errTooLarge = errors.New("it unpacks to more than this program reads of one document")

// unpacking reads the parts of one document up to a limit for all of them.
type unpacking struct {
	from io.Reader
	left int64
	run  int // since the last tag: one endless word is held whole in memory
}

func (u *unpacking) Read(p []byte) (int, error) {
	if u.left <= 0 {
		return 0, errTooLarge
	}

	if int64(len(p)) > u.left {
		p = p[:u.left]
	}

	n, err := u.from.Read(p)
	u.left -= int64(n)

	if at := bytes.LastIndexByte(p[:max(n, 0)], '<'); at >= 0 {
		u.run = n - at
	} else if u.run += n; u.run > mostInOne {
		return 0, errTooLarge
	}

	return n, err
}

// charData adds the text of an XML document to b, ignoring every tag.
func charData(r io.Reader, b *strings.Builder) error {
	decoder := xml.NewDecoder(r)

	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return nil
		}

		if err != nil {
			return err
		}

		switch t := token.(type) {
		case xml.CharData:
			if room := mostText - b.Len(); len(t) > room {
				b.Write(t[:max(room, 0)])

				return errTooLarge
			}

			b.Write(t)
		case xml.StartElement:
			// A paragraph or row break is the only structure worth keeping;
			// without it every sentence in the file runs into the next.
			// OpenDocument names its own: h for headings, line-break,
			// table-row and table-cell, and s for a run of spaces.
			switch t.Name.Local {
			case "p", "h", "br", "tr", "row", "line-break", "table-row":
				b.WriteString("\n")
			case "tab", "tc", "c", "table-cell":
				b.WriteString("\t")
			case "s":
				b.WriteString(" ")
			}
		}
	}
}

// collapse tidies the blank lines these formats leave behind.
func collapse(text string) string {
	lines := strings.Split(text, "\n")

	out := make([]string, 0, len(lines))

	blank := 0

	for _, line := range lines {
		line = strings.TrimRight(line, " \t\r")

		if strings.TrimSpace(line) == "" {
			blank++

			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}

		out = append(out, line)
	}

	return strings.Join(out, "\n")
}
