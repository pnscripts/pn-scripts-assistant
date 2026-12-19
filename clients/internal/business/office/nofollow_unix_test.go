//go:build unix

package office

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// The review's finding 19: the look for a link and the open are two
// steps. A link put in a file's place between them is not followed.
func TestAnOpenDoesNotFollowALinkPutThereAfterTheLook(t *testing.T) {
	folder, outside := t.TempDir(), t.TempDir()

	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("not the office's"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(folder, "audit"), 0o755); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(folder, "audit", "s1.jsonl")
	if err := os.Symlink(secret, link); err != nil {
		t.Skip("no links here")
	}

	// What every reader and writer here does after its look, as if the
	// link had been put there in between.
	if f, err := openRead(link); err == nil {
		f.Close()
		t.Error("a link was opened for reading")
	} else if Why(notALink("audit/s1.jsonl", err)) != FileLink {
		t.Errorf("a link met at the open is said as: %v", err)
	}

	if f, err := os.OpenFile(link, os.O_WRONLY|os.O_CREATE|os.O_APPEND|noFollow, 0o644); err == nil {
		f.Close()
		t.Error("a link was opened for adding to")
	}

	if f, err := os.OpenFile(link, os.O_WRONLY|noFollow, 0); err == nil {
		f.Close()
		t.Error("a link was opened for cutting")
	}

	if raw, _ := os.ReadFile(secret); string(raw) != "not the office's" {
		t.Errorf("the file outside the office was touched: %q", raw)
	}
}

func TestALargeFileIsWrittenInPiecesWholeOrNotAtAll(t *testing.T) {
	folder := t.TempDir()

	data := make([]byte, 3*Piece+17)
	for i := range data {
		data[i] = byte(i)
	}

	pieces := 0

	if err := WriteStream(folder, "library/files/x.bin", bytesReader(data), func(int64) { pieces++ }, nil); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(folder, "library", "files", "x.bin"))
	if err != nil || len(got) != len(data) || pieces != 4 {
		t.Fatalf("%d bytes in %d pieces, %v", len(got), pieces, err)
	}

	// A check that says no leaves nothing behind, not even the old file
	// changed.
	err = WriteStream(folder, "library/files/x.bin", bytesReader([]byte("other")), nil, func(int64) error { return os.ErrInvalid })
	if err == nil {
		t.Fatal("written past its check")
	}

	names, _ := os.ReadDir(filepath.Join(folder, "library", "files"))
	again, _ := os.ReadFile(filepath.Join(folder, "library", "files", "x.bin"))

	if len(names) != 1 || len(again) != len(data) {
		t.Errorf("after a refused write: %v, %d bytes", names, len(again))
	}

	f, size, err := OpenFile(folder, "library/files/x.bin", int64(len(data)))
	if err != nil || size != int64(len(data)) {
		t.Fatal(size, err)
	}

	f.Close()

	if _, _, err := OpenFile(folder, "library/files/x.bin", 10); Why(err) != FileTooBig {
		t.Errorf("a file larger than it may be: %v", err)
	}
}

type byteSource struct {
	data []byte
	at   int
}

func (b *byteSource) Read(p []byte) (int, error) {
	if b.at >= len(b.data) {
		return 0, io.EOF
	}

	n := copy(p, b.data[b.at:])
	b.at += n

	return n, nil
}

func bytesReader(data []byte) *byteSource { return &byteSource{data: data} }
