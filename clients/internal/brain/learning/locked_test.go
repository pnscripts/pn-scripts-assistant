package learning

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A document that would not open is told apart when it is locked with a
// password, so the screen can say so instead of "it would not open".
func TestLockedDocumentsAreToldApart(t *testing.T) {
	dir := t.TempDir()

	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}

		return path
	}

	cfb := []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

	cases := map[string]bool{
		// A PDF with a security handler in its trailer.
		write("locked.pdf", []byte("%PDF-1.7\n1 0 obj<<>>endobj\ntrailer<</Root 1 0 R/Encrypt 5 0 R>>\n%%EOF\n")): true,
		// Far into a long file: the trailer is at the end.
		write("long.pdf", []byte("%PDF-1.4\n"+strings.Repeat("x", 3<<20)+"trailer<</Encrypt 9 0 R>>\n%%EOF")): true,
		write("plain.pdf", []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n")):            false,
		// Word and Excel keep a protected file in an older container.
		write("locked.docx", append(cfb, make([]byte, 600)...)): true,
		write("locked.xlsx", append(cfb, make([]byte, 600)...)): true,
		write("plain.docx", []byte("PK\x03\x04 a zip")):         false,
		write("notes.txt", append(cfb, []byte("text")...)):      false,
	}

	for path, want := range cases {
		if got := Locked(path); got != want {
			t.Errorf("%s: locked %v, want %v", filepath.Base(path), got, want)
		}
	}

	if Locked(filepath.Join(dir, "gone.pdf")) {
		t.Error("a file that is not there is locked")
	}
}
