package learning

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"pn-scripts-assistant/internal/brain/lowpriority"
)

/*
 * MostIndexed is how much of one document the passage index reads.
 *
 * Far more than MostOfADocument, which is for knowing what a document is
 * about: a passage index is for finding the clause on page forty, so it reads
 * the whole of anything a person writes (four megabytes of text is some two
 * thousand pages) and stops only at what is not a document but a dump.
 */
const MostIndexed = 4 << 20

/*
 * WholeTextOf reads all of a document for the passage index, as its reader
 * gives it: a PDF keeps the form feed at the end of each page and its blank
 * lines, and a text file is not tidied, so pages and lines are counted as
 * they are in the file. Empty with no error means nothing readable, as for
 * TextOf. Formats that are rows or records rather than writing (.csv, .log)
 * are left out. What was read only in part comes with a PartError.
 */
func WholeTextOf(ctx context.Context, path string) (string, error) {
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

	return bounded(ctx, func() (string, error) { return wholeText(ctx, path) })
}

func wholeText(ctx context.Context, path string) (string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt", ".md", ".markdown", ".rst":
		return wholePlainText(path)

	case ".docx", ".dotx":
		return insideOfficeUpTo(path, "word/document.xml", MostIndexed)

	case ".odt", ".ods", ".odp":
		return insideOfficeUpTo(path, "content.xml", MostIndexed)

	case ".xlsx":
		return insideOfficeUpTo(path, "xl/sharedStrings.xml", MostIndexed)

	case ".pptx":
		return insidePresentationUpTo(path, MostIndexed)

	case ".pdf":
		return wholePDF(ctx, path)
	}

	return "", nil
}

func wholePlainText(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}

	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(bufio.NewReader(f), MostIndexed+1))
	if err != nil {
		return "", err
	}

	raw, part := upTo(raw, MostIndexed)
	raw = asUTF8(raw)

	if !looksLikeText(raw) {
		return "", nil
	}

	return string(raw), part
}

func wholePDF(ctx context.Context, path string) (string, error) {
	if !HavePDFReader() {
		return "", nil
	}

	out, err := lowpriority.Output(exec.CommandContext(ctx, "pdftotext", "-layout", "-q",
		"-enc", "UTF-8", path, "-"))
	if err != nil {
		return "", fmt.Errorf("could not read %s: %w", filepath.Base(path), err)
	}

	out, part := upTo(out, MostIndexed)

	return string(out), part
}

// upTo is at most that many bytes of a text, and that there is more.
func upTo(raw []byte, most int) ([]byte, error) {
	if len(raw) <= most {
		return wholeRunes(raw), nil
	}

	return wholeRunes(raw[:most]), PartError{}
}

// wholeRunes drops a character cut in two at the end of raw, so a cap that
// falls inside a Cyrillic letter does not make the text look like a binary.
func wholeRunes(raw []byte) []byte {
	for i := 0; i < utf8.UTFMax && len(raw) > 0; i++ {
		r, size := utf8.DecodeLastRune(raw)
		if r != utf8.RuneError || size != 1 {
			return raw
		}

		raw = raw[:len(raw)-1]
	}

	return raw
}
