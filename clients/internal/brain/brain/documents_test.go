package brain

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The Documents screen (interface 2.0, step 2): every learned document with
 * a state a person understands, a pause that holds the reading, reading
 * again what would not read, documents added from the screen, and the text
 * of a scan recognised on request.
 */

func knowledgeFile(t *testing.T, b *Brain, name string, data []byte) string {
	t.Helper()

	folder := places.Knowledge(b.Root)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(folder, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

var compound = append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 600)...)

func stateOf(t *testing.T, b *Brain, name string) DocumentRow {
	t.Helper()

	over, err := b.DocumentsOverview()
	if err != nil {
		t.Fatal(err)
	}

	for _, d := range over.Documents {
		if d.Name == name {
			return d
		}
	}

	t.Fatalf("%s is not listed: %+v", name, over.Documents)

	return DocumentRow{}
}

func TestEachDocumentHasAStateAPersonUnderstands(t *testing.T) {
	b := quietBrain(t)

	learnedDocument(t, b)
	knowledgeFile(t, b, "otchet.xlsx", compound)
	knowledgeFile(t, b, "broken.docx", []byte("not a zip"))

	indexAll(t, b)

	scan := knowledgeFile(t, b, "scan.pdf", []byte("%PDF-1.4"))
	info, _ := os.Stat(scan)

	if _, err := b.DB.IndexDocumentWhy(0, scan, info.Size(), info.ModTime(), nil, store.ReasonNoText); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{
		"naem.txt":    DocReady,
		"otchet.xlsx": DocLocked,
		"broken.docx": DocUnreadable,
		"scan.pdf":    DocScan,
	} {
		if got := stateOf(t, b, name); got.State != want {
			t.Errorf("%s: %q, want %q", name, got.State, want)
		}
	}

	// Kept in the knowledge folder itself: no folder to name; in a folder
	// of it, that folder.
	if row := stateOf(t, b, "naem.txt"); row.Path == "" || row.Folder != "" {
		t.Errorf("%+v", row)
	}

	sub := filepath.Join(places.Knowledge(b.Root), "Договори")
	_ = os.MkdirAll(sub, 0o700)
	_ = os.WriteFile(filepath.Join(sub, "наем.txt"), []byte("Наемът е петстотин евро на месец, платим до пето число."), 0o600)

	if err := b.ReadAdded(context.Background(), filepath.Join(sub, "наем.txt")); err != nil {
		t.Fatal(err)
	}

	if row := stateOf(t, b, "наем.txt"); row.Folder != "Договори" {
		t.Errorf("%+v", row)
	}

	// With the model for meaning known to be here, a document whose
	// passages are not yet embedded is still being read, with how far.
	b.passageIdx.mu.Lock()
	b.passageIdx.checked, b.passageIdx.have = time.Now(), true
	b.passageIdx.mu.Unlock()

	if got := stateOf(t, b, "naem.txt"); got.State != DocReading || got.Percent != 0 {
		t.Errorf("%+v", got)
	}

	over, _ := b.DocumentsOverview()
	if over.Total != 5 || over.Reading != 2 {
		t.Errorf("total %d, reading %d", over.Total, over.Reading)
	}
}

// A protected file is never listed, nor its text given.
func TestAProtectedDocumentIsNotListed(t *testing.T) {
	b := quietBrain(t)

	path := filepath.Join(t.TempDir(), ".ssh", "notes.txt")
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, []byte("x"), 0o600)

	if _, err := b.DB.IndexDocument(0, path, 1, time.Now(), []store.DocPassage{{N: 1, Text: "secret words"}}); err != nil {
		t.Fatal(err)
	}

	if !b.hiddenPassage(path) {
		t.Skip("this machine's rules do not protect ~/.ssh")
	}

	over, _ := b.DocumentsOverview()
	if len(over.Documents) != 0 {
		t.Errorf("listed: %+v", over.Documents)
	}

	if _, err := b.DocumentText(path); err == nil {
		t.Error("its text was given")
	}
}

func TestPauseHoldsTheReadingOverARestart(t *testing.T) {
	b := quietBrain(t)

	learnedDocument(t, b)

	if err := b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	if b.readingRound(context.Background()) {
		t.Fatal("a paused round read")
	}

	if docs, _ := b.DB.IndexedDocuments("bge-m3"); len(docs) != 0 {
		t.Fatalf("read while paused: %+v", docs)
	}

	if !b.Settings().PauseReading {
		t.Error("the pause is not in the settings")
	}

	if over, _ := b.DocumentsOverview(); !over.Paused {
		t.Error("the overview does not say it is paused")
	}

	if err := b.PauseDocuments(false); err != nil {
		t.Fatal(err)
	}

	select {
	case <-b.readingWake():
	default:
		t.Error("lifting the pause did not wake the reading")
	}

	if !b.readingRound(context.Background()) {
		t.Fatal("nothing read after the pause was lifted")
	}
}

// "Read again" takes back what would not read, so the next round tries it,
// lifts a pause, and wakes the reading.
func TestReadAgainTriesWhatWouldNotRead(t *testing.T) {
	b := quietBrain(t)

	knowledgeFile(t, b, "broken.docx", []byte("not a zip"))
	learnedDocument(t, b)
	indexAll(t, b)

	_ = b.PauseDocuments(true)

	n, err := b.ReadDocumentsAgain()
	if err != nil || n != 1 {
		t.Fatalf("%d taken back, %v", n, err)
	}

	if b.Settings().PauseReading {
		t.Error("the pause stayed")
	}

	select {
	case <-b.readingWake():
	default:
		t.Error("the reading was not woken")
	}

	if !b.indexPassages(context.Background()) {
		t.Error("the next round did not try it again")
	}

	if got := stateOf(t, b, "naem.txt"); got.State != DocReady {
		t.Errorf("a document read fine was touched: %+v", got)
	}
}

func TestADocumentAddedFromTheScreenIsKeptAndRead(t *testing.T) {
	b := quietBrain(t)

	path, err := b.AddDocument("../Договор за наем.txt", strings.NewReader("Наемът е петстотин евро на месец, платим до пето число."))
	if err != nil {
		t.Fatal(err)
	}

	if filepath.Dir(path) != places.Knowledge(b.Root) || filepath.Base(path) != "Договор за наем.txt" {
		t.Fatalf("kept at %s", path)
	}

	again, err := b.AddDocument("Договор за наем.txt", strings.NewReader("второ"))
	if err != nil || filepath.Base(again) != "Договор за наем (2).txt" {
		t.Fatalf("%s %v", again, err)
	}

	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "петстотин") {
		t.Fatal("the first was written over")
	}

	for _, bad := range []string{"", ".", "..", ".hidden.txt", "program.exe", "снимка.png"} {
		if _, err := b.AddDocument(bad, strings.NewReader("x")); err == nil {
			t.Errorf("%q was kept", bad)
		}
	}

	big := strings.NewReader(strings.Repeat("x", MostAddedBytes+1))
	if _, err := b.AddDocument("big.txt", big); err == nil {
		t.Error("a file over the limit was kept")
	}

	if _, err := os.Stat(filepath.Join(places.Knowledge(b.Root), "big.txt")); err == nil {
		t.Error("the part of a file over the limit was left behind")
	}

	if err := b.ReadAdded(context.Background(), path); err != nil {
		t.Fatal(err)
	}

	if got := stateOf(t, b, "Договор за наем.txt"); got.State != DocReady {
		t.Errorf("%+v", got)
	}

	text, err := b.DocumentText(path)
	if err != nil || len(text) != 1 || !strings.Contains(text[0].Text, "петстотин") {
		t.Fatalf("%+v %v", text, err)
	}
}

func TestTheTextOfAScanIsRecognisedOnRequest(t *testing.T) {
	b := quietBrain(t)

	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")

	script := func(name, body string) {
		_ = os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755)
	}

	script("pdftoppm", `for last; do :; done; printf x > "$last-1.png"; printf x > "$last-2.png"`)

	// A PDF counts as readable only where pdftotext is (learning.CanRead):
	// a stand-in, so the test does not need poppler-utils installed.
	script("pdftotext", `exit 0`)

	scan := knowledgeFile(t, b, "scan.pdf", []byte("%PDF-1.4"))
	info, _ := os.Stat(scan)

	if _, err := b.DB.IndexDocumentWhy(0, scan, info.Size(), info.ModTime(), nil, store.ReasonNoText); err != nil {
		t.Fatal(err)
	}

	// Nothing here reads pictures: said, and the scan stays a scan.
	if err := b.recogniseNow(context.Background(), scan); !errors.Is(err, tools.ErrNoReader) {
		t.Fatalf("%v", err)
	}

	if got := stateOf(t, b, "scan.pdf"); got.State != DocScan || got.Said != "noReader" {
		t.Fatalf("%+v", got)
	}

	script("tesseract", `if [ "$1" = "--list-langs" ]; then printf 'eng\n'; exit 0; fi
echo "Наемът е петстотин евро, $(basename $1)"`)

	if err := b.recogniseNow(context.Background(), scan); err != nil {
		t.Fatal(err)
	}

	got := stateOf(t, b, "scan.pdf")
	if got.State != DocReady || !got.Recognised || got.Pages != 2 || got.Said != "" {
		t.Fatalf("%+v", got)
	}

	// Only what is in the index can be recognised.
	if err := b.recogniseNow(context.Background(), filepath.Join(t.TempDir(), "x.pdf")); err == nil {
		t.Error("a file outside the index was recognised")
	}
}

// The guides the program ships into the knowledge folder are its own, not
// its person's documents: searched, never listed.
func TestTheProgramsOwnGuidesAreNotListed(t *testing.T) {
	b := quietBrain(t)

	learnedDocument(t, b)
	indexAll(t, b)

	over, _ := b.DocumentsOverview()
	if over.Total != 1 || over.Documents[0].Name != "naem.txt" {
		t.Fatalf("%d listed, first %+v", over.Total, over.Documents[0])
	}

	if docs, _ := b.DB.IndexedDocuments("bge-m3"); len(docs) < 2 {
		t.Skip("no guides were installed in this brain")
	}
}

// Names Windows reads as something else are refused everywhere: a colon
// writes into a stream of another file, a device name is a device
// (review, 06.12.2026).
func TestNamesWindowsReadsOtherwiseAreRefused(t *testing.T) {
	b := quietBrain(t)

	for _, bad := range []string{"notes.txt:x.pdf", "NUL.pdf", "con.txt", "Com1.docx", "lpt9.md", "a\x00b.txt"} {
		if _, err := b.AddDocument(bad, strings.NewReader("x")); err == nil {
			t.Errorf("%q was kept", bad)
		}
	}

	if _, err := b.AddDocument("Console.txt", strings.NewReader("x")); err != nil {
		t.Errorf("an ordinary name was refused: %v", err)
	}
}

// Recognise is for a scan only, and one at a time even when asked twice at
// once (review, 06.12.2026).
func TestRecogniseIsForOneScanAtATime(t *testing.T) {
	b := quietBrain(t)

	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	_ = os.WriteFile(filepath.Join(bin, "pdftoppm"), []byte("#!/bin/sh\nsleep 1\nfor last; do :; done; printf x > \"$last-1.png\"\n"), 0o755)

	scan := knowledgeFile(t, b, "scan.pdf", []byte("%PDF-1.4"))
	info, _ := os.Stat(scan)
	_, _ = b.DB.IndexDocumentWhy(0, scan, info.Size(), info.ModTime(), nil, store.ReasonNoText)

	text := knowledgeFile(t, b, "text.pdf", []byte("%PDF-1.4 text"))
	info, _ = os.Stat(text)
	_, _ = b.DB.IndexDocumentWhy(0, text, info.Size(), info.ModTime(), []store.DocPassage{{N: 1, Text: "Наемът е петстотин."}}, "")

	if err := b.StartRecognising(text); err == nil {
		t.Error("a PDF with text was recognised over its text")
	}

	errs := make(chan error, 2)

	for range 2 {
		go func() { errs <- b.StartRecognising(scan) }()
	}

	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) {
		t.Errorf("two at once: %v, %v", first, second)
	}

	for range 100 {
		if stateOf(t, b, "scan.pdf").State != DocRecognising {
			break
		}

		time.Sleep(50 * time.Millisecond)
	}
}

// A document read now (added while the reading is paused) says it is read
// now, not paused.
func TestADocumentReadNowIsSaidSo(t *testing.T) {
	b := quietBrain(t)

	path := learnedDocument(t, b)
	indexAll(t, b)
	_ = b.PauseDocuments(true)
	b.markDocument(path, DocReading)

	if row := stateOf(t, b, "naem.txt"); row.State != DocReading || !row.Now {
		t.Errorf("%+v", row)
	}
}

// The program's own guides are not among the places a search shows.
func TestTheProgramsGuidesAreNotFound(t *testing.T) {
	b := quietBrain(t)

	learnedDocument(t, b)
	indexAll(t, b)

	hits, _, err := b.SearchDocuments(context.Background(), "skills profiles assistant")
	if err != nil {
		t.Fatal(err)
	}

	for _, h := range hits {
		if strings.Contains(h.Path, string(filepath.Separator)+"guides"+string(filepath.Separator)) {
			t.Errorf("a guide was found: %s", h.Path)
		}
	}
}

// A reading of the same file ending does not take the "recognising" mark
// away, so a second scan still waits (review pass 2, 06.12.2026).
func TestReadingTheSameFileKeepsTheRecognisingMark(t *testing.T) {
	b := quietBrain(t)

	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	_ = os.WriteFile(filepath.Join(bin, "pdftoppm"), []byte("#!/bin/sh\nsleep 2\nexit 1\n"), 0o755)

	var scans []string

	for _, name := range []string{"a.pdf", "b.pdf"} {
		p := knowledgeFile(t, b, name, []byte("%PDF-1.4"))
		info, _ := os.Stat(p)
		_, _ = b.DB.IndexDocumentWhy(0, p, info.Size(), info.ModTime(), nil, store.ReasonNoText)
		scans = append(scans, p)
	}

	if err := b.StartRecognising(scans[0]); err != nil {
		t.Fatal(err)
	}

	// What ReadAdded does when it ends.
	b.markDocument(scans[0], DocReading)
	b.markDocument(scans[0], "")

	if err := b.StartRecognising(scans[1]); !errors.Is(err, ErrRecognising) {
		t.Errorf("a second scan started while the first is recognised: %v", err)
	}

	if got := stateOf(t, b, "a.pdf"); got.State != DocRecognising {
		t.Errorf("%+v", got)
	}

	for range 100 {
		if stateOf(t, b, "a.pdf").State != DocRecognising {
			break
		}

		time.Sleep(50 * time.Millisecond)
	}
}
