package docindex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/store"
)

func reasons(t *testing.T, db *store.DB) map[string]string {
	t.Helper()

	docs, err := db.IndexedDocuments(Model)
	if err != nil {
		t.Fatal(err)
	}

	out := map[string]string{}

	for _, d := range docs {
		out[filepath.Base(d.Path)] = d.Reason
	}

	return out
}

// Each document that holds nothing says why: no text (a scan), a password,
// or a file that would not open; one read fine says nothing.
func TestADocumentThatHoldsNothingSaysWhy(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	write(t, filepath.Join(dir, "naem.txt"), lease)
	write(t, filepath.Join(dir, "broken.docx"), "not a zip at all")

	cfb := string([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) + strings.Repeat("\x00", 600)
	write(t, filepath.Join(dir, "otchet.xlsx"), cfb)

	// Text that is not text: a binary with a .txt name reads as nothing.
	if err := os.WriteFile(filepath.Join(dir, "scan.txt"), []byte(strings.Repeat("\x00\x01\x02\xff", 400)), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, EachBite); err != nil {
		t.Fatal(err)
	}

	got := reasons(t, db)
	want := map[string]string{
		"naem.txt":    "",
		"broken.docx": store.ReasonUnreadable,
		"otchet.xlsx": store.ReasonLocked,
		"scan.txt":    store.ReasonNoText,
	}

	for name, reason := range want {
		if r, ok := got[name]; !ok || r != reason {
			t.Errorf("%s: reason %q (in the index %v), want %q", name, r, ok, reason)
		}
	}
}

// A document added from the screen is read at once, without waiting for a
// round; one outside every place is refused, so the next round would not
// forget it.
func TestADocumentAddedIsReadAtOnce(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "naem.txt")

	write(t, path, lease)

	if err := ReadOne(context.Background(), db, []Root{rootOf(t, dir)}, path); err != nil {
		t.Fatal(err)
	}

	docs, _ := db.IndexedDocuments(Model)
	if len(docs) != 1 || docs[0].Passages != count(lease) {
		t.Fatalf("%+v", docs)
	}

	// Again: the same row, not a second one.
	if err := ReadOne(context.Background(), db, []Root{rootOf(t, dir)}, path); err != nil {
		t.Fatal(err)
	}

	if docs, _ = db.IndexedDocuments(Model); len(docs) != 1 {
		t.Fatalf("%d rows", len(docs))
	}

	elsewhere := filepath.Join(t.TempDir(), "x.txt")
	write(t, elsewhere, lease)

	if err := ReadOne(context.Background(), db, []Root{rootOf(t, dir)}, elsewhere); err == nil {
		t.Error("a document under no place was read into the index")
	}
}

// The text recognised in a scan is kept as its passages, page by page, and
// the round after does not read the scan again over it.
func TestRecognisedTextIsKept(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "scan.txt")

	if err := os.WriteFile(path, []byte(strings.Repeat("\x00\x01\x02\xff", 400)), 0o600); err != nil {
		t.Fatal(err)
	}

	roots := []Root{rootOf(t, dir)}

	_, _ = Take(context.Background(), db, roots, nil, Model, EachBite)

	if err := KeepRecognised(db, roots, path, []string{"Първа страница.", "", "Наемът е петстотин евро."}); err != nil {
		t.Fatal(err)
	}

	docs, _ := db.IndexedDocuments(Model)
	if len(docs) != 1 || docs[0].Reason != store.ReasonRecognised || docs[0].Pages != 3 || docs[0].Passages != 2 {
		t.Fatalf("%+v", docs)
	}

	if bite, _ := Take(context.Background(), db, roots, nil, Model, EachBite); bite.Read+bite.Unreadable != 0 {
		t.Errorf("the scan was read again over its recognised text: %+v", bite)
	}

	if docs, _ = db.IndexedDocuments(Model); docs[0].Reason != store.ReasonRecognised {
		t.Errorf("%+v", docs)
	}
}

// A document dropped on the screen while a round lists it is read by both:
// it is still one document in the index, not two (review, 06.12.2026).
func TestADocumentReadTwiceAtOnceIsOneDocument(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "naem.txt")

	write(t, path, lease)

	was := readText
	readText = func(ctx context.Context, p string) (string, error) {
		time.Sleep(150 * time.Millisecond)

		return was(ctx, p)
	}

	defer func() { readText = was }()

	roots := []Root{rootOf(t, dir)}
	done := make(chan struct{})

	go func() {
		defer close(done)

		_, _ = Take(context.Background(), db, roots, nil, Model, EachBite)
	}()

	if err := ReadOne(context.Background(), db, roots, path); err != nil {
		t.Fatal(err)
	}

	<-done

	if docs, _ := db.IndexedDocuments(Model); len(docs) != 1 {
		t.Fatalf("%d rows for one document", len(docs))
	}
}

// Read again gives a document that ran out of time all its tries again.
func TestTriesCanBeForgotten(t *testing.T) {
	var tries Tries

	when := time.Now()

	for i := 1; i < MostTimeouts; i++ {
		if tries.ranOut("/a.pdf", 1, when) {
			t.Fatalf("set aside after %d", i)
		}
	}

	tries.Forget()

	for i := 1; i < MostTimeouts; i++ {
		if tries.ranOut("/a.pdf", 1, when) {
			t.Fatalf("after Forget, set aside after %d", i)
		}
	}
}
