package learning

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
)

/*
 * Locked reports whether a document is protected with a password, for a
 * document that would not be read: said on the Documents screen as "needs a
 * password" rather than "would not open".
 *
 * A PDF names its security handler (/Encrypt) in its trailer, near the end
 * or, linearised, near the start: the file is searched whole, which is at
 * most BiggestWorthOpening and happens once, for a file that already failed.
 * Word, Excel and PowerPoint keep a protected file in the older compound
 * container instead of a zip; a .docx, .xlsx or .pptx that begins with that
 * container's signature is one.
 */
func Locked(path string) bool {
	if !ordinary(path) {
		return false
	}

	f, err := os.Open(path)
	if err != nil {
		return false
	}

	defer f.Close()

	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf":
		return holds(io.LimitReader(f, BiggestWorthOpening), []byte("/Encrypt"))

	case ".docx", ".dotx", ".xlsx", ".pptx":
		head := make([]byte, len(compoundFile))
		if _, err := io.ReadFull(f, head); err != nil {
			return false
		}

		return bytes.Equal(head, compoundFile)
	}

	return false
}

// compoundFile begins every file of the older Office container.
var compoundFile = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

// holds reports whether r contains word, reading it in pieces.
func holds(r io.Reader, word []byte) bool {
	buf := make([]byte, 64<<10)
	carry := 0

	for {
		n, err := r.Read(buf[carry:])
		end := carry + n

		if bytes.Contains(buf[:end], word) {
			return true
		}

		if err != nil {
			return false
		}

		// Keep the tail, so a word cut by the piece is still found.
		keep := len(word) - 1
		if end < keep {
			keep = end
		}

		copy(buf, buf[end-keep:end])
		carry = keep
	}
}
