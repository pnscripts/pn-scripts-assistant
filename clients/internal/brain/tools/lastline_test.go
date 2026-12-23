package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * The last line holds in every tool that writes where it is told to
 * (advisory sweep, 2.0.2).
 *
 * A protected place is asked about before a tool runs, and each tool that
 * writes a file refuses one that was not asked about, for a call that
 * reached it some other way (GuardSensitive). Two tools wrote without that
 * second lock: edit_document and the photograph of a page that
 * drive_browser saves. Found by giving every tool a link to a key.
 */
func TestADocumentInAProtectedPlaceIsNotEditedUnasked(t *testing.T) {
	home := t.TempDir()

	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}

	const body = `<w:document><w:body><w:p><w:r><w:t>the old words</w:t></w:r></w:p></w:body></w:document>`

	kept := filepath.Join(home, ".ssh", "letter.docx")

	if err := os.Rename(aDocx(t, body), kept); err != nil {
		t.Fatal(err)
	}

	before, _ := os.ReadFile(kept)

	paths := map[string]string{"by its own path": kept}

	link := filepath.Join(home, "letter.docx")
	if err := os.Symlink(kept, link); err == nil {
		paths["through a link"] = link
	}

	for how, path := range paths {
		raw, _ := json.Marshal(map[string]string{"path": path, "find": "the old words", "replace": "words the model chose"})

		out, err := EditDocument{}.Execute(context.Background(), raw)

		if err == nil || !strings.Contains(err.Error(), "protected") {
			t.Errorf("%s: a document in a protected folder was edited with no question anywhere: %q %v", how, out, err)
		}

		if after, _ := os.ReadFile(kept); string(after) != string(before) {
			t.Fatalf("%s: the document was changed", how)
		}
	}

	// And one that is nobody's secret is edited as before.
	plain := aDocx(t, body)

	raw, _ := json.Marshal(map[string]string{"path": plain, "find": "the old words", "replace": "the new words"})

	if _, err := (EditDocument{}).Execute(context.Background(), raw); err != nil {
		t.Fatalf("an ordinary document was refused: %v", err)
	}

	if !strings.Contains(partOf(t, plain, "word/document.xml"), "the new words") {
		t.Error("an ordinary document was not edited")
	}
}

func TestAPagesPhotographIsNotSavedIntoAProtectedPlaceUnasked(t *testing.T) {
	// No browser can be found, so none is started: the refusal has to come
	// before one is looked for.
	t.Setenv("PATH", t.TempDir())

	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)

	for _, path := range []string{
		filepath.Join(home, ".ssh", "authorized_keys"),
		filepath.Join(home, "project", ".env"),
	} {
		raw, _ := json.Marshal(map[string]string{"action": "screenshot", "tab": "1", "path": path})

		_, err := DriveBrowser{}.Execute(context.Background(), raw)

		if err == nil || !strings.Contains(err.Error(), "protected") {
			t.Errorf("a photograph would be saved over %s with no question anywhere: %v", path, err)
		}
	}

	// An ordinary place is not refused for being a path: it gets as far as
	// looking for the browser.
	raw, _ := json.Marshal(map[string]string{"action": "screenshot", "tab": "1", "path": filepath.Join(home, "shot.png")})

	if _, err := (DriveBrowser{}).Execute(context.Background(), raw); err == nil || strings.Contains(err.Error(), "protected") {
		t.Errorf("an ordinary place was refused as protected: %v", err)
	}
}
