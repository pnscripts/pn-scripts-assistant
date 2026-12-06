package tools

import (
	"archive/zip"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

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
}

func (ReadDocument) Name() string { return "read_document" }

func (ReadDocument) Description() string {
	return "Read the text of a PDF, Word document (.docx), OpenDocument file (.odt, .ods, .odp), " +
		"spreadsheet (.xlsx, read as rows with tabs between cells) or presentation, and the text in " +
		"a scan or a photo (.png, .jpg, .tif and scanned PDFs, read on this machine). Use this rather " +
		"than read_file for anything that is not plain text. To find what a document says about " +
		"something, give a question: you get only the passages that answer it, best first, each with " +
		"its page, from the whole document however long. Cite each passage you use by its source number."
}

func (ReadDocument) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "Absolute path to the document"},
			"question": {"type": "string", "description": "What to find in it, in the words of the question. Leave out to read the whole document."}
		},
		"required": ["path"]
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

	if q := strings.TrimSpace(a.Question); q != "" {
		return Say(lang, "Search the document ", "Търсене в документа ") + a.Path +
			Say(lang, " for: ", ": ") + q
	}

	return Say(lang, "Read the document ", "Прочитане на документа ") + a.Path
}

func (t ReadDocument) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct {
		Path     string `json:"path"`
		Question string `json:"question"`
	}

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	if err := GuardSensitive(ctx, a.Path); err != nil {
		return "", err
	}

	if !filepath.IsAbs(a.Path) {
		return "", fmt.Errorf("give an absolute path, not %q", a.Path)
	}

	text, err := t.textOf(ctx, a.Path)
	if err != nil {
		return "", err
	}

	if question := strings.TrimSpace(a.Question); question != "" {
		return passagesFor(filepath.Base(a.Path), text, question), nil
	}

	return cut(text), nil
}

/*
 * passagesFor is a document's passages that answer a question, as the model reads
 * them: what was searched, how much of it, then each passage with its place.
 *
 * The whole text is searched, never the part cut for reading out: a clause on
 * page forty is exactly what somebody asking a question is after.
 */
func passagesFor(name, text, question string) string {
	all := passages.Split(text)
	hits := passages.Best(all, question, MostPassages)

	if len(hits) == 0 {
		return fmt.Sprintf("No passage of %s (%d passages) holds the words of the question. "+
			"Ask again with the words the document would use, or read it without a question.", name, len(all))
	}

	var b strings.Builder

	fmt.Fprintf(&b, "%s: the %d passages of %d that best match the question, best first.\n\n",
		name, len(hits), len(all))

	for _, h := range hits {
		b.WriteString(passages.Block(h.Passage))
		b.WriteString("\n")
	}

	return b.String()
}

// textOf is everything a document says, however long.
func (t ReadDocument) textOf(ctx context.Context, path string) (string, error) {
	var (
		text string
		err  error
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
		text, err = officeText(path, "word/document.xml")
	case ".xlsx":
		text, err = spreadsheetText(path)
	case ".pptx":
		text, err = officeText(path, "ppt/slides/")
	case ".odt", ".ods", ".odp":
		text, err = officeText(path, "content.xml")
	case ".doc", ".xls", ".ppt", ".rtf":
		text, err = convertedText(ctx, path)
	default:
		return "", fmt.Errorf(
			"%s is not a document format this reads; for plain text use read_file",
			filepath.Ext(path))
	}

	if err != nil {
		return "", err
	}

	text = strings.TrimSpace(collapse(text))

	if text == "" {
		return "", fmt.Errorf("%s has no text in it that could be read; it may be "+
			"scanned pictures rather than text", path)
	}

	return text, nil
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
func officeText(path, want string) (string, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("cannot open %s: %w", path, err)
	}

	defer archive.Close()

	var b strings.Builder

	for _, f := range archive.File {
		if !strings.HasPrefix(f.Name, want) {
			continue
		}

		body, err := f.Open()
		if err != nil {
			continue
		}

		text, err := charData(body)

		body.Close()

		if err != nil {
			continue
		}

		b.WriteString(text)
		b.WriteString("\n")
	}

	// A spreadsheet with no shared strings is one whose cells are all numbers
	// or all inline; the sheets themselves still have them.
	if strings.TrimSpace(b.String()) == "" && strings.HasPrefix(want, "xl/") {
		return officeText(path, "xl/worksheets/")
	}

	return b.String(), nil
}

// charData pulls the text out of an XML document, ignoring every tag.
func charData(r io.Reader) (string, error) {
	decoder := xml.NewDecoder(r)

	var b strings.Builder

	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return b.String(), nil
		}

		if err != nil {
			return b.String(), err
		}

		switch t := token.(type) {
		case xml.CharData:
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
