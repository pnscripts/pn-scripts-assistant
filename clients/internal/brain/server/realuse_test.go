package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * A folder of five documents just added (27.12.2026: the page said "No
 * documents yet" for minutes): its person is told how many documents, and
 * the list says that they wait.
 */
func TestAFolderJustAddedIsNotSaidToBeEmpty(t *testing.T) {
	ts, _, _ := newServer(t)
	folder := t.TempDir()

	for i := 0; i < 5; i++ {
		var out bytes.Buffer

		z := zip.NewWriter(&out)
		w, _ := z.Create("word/document.xml")
		fmt.Fprintf(w, `<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>Paper %d of the shop.</w:t></w:r></w:p></w:body></w:document>`, i)
		z.Close()

		if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("Paper %d.docx", i)), out.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	body, _ := json.Marshal(map[string]string{"path": folder, "kind": "documents"})

	res, err := http.Post(ts.URL+"/api/places", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var said map[string]any

	if err := json.NewDecoder(res.Body).Decode(&said); err != nil || said["documents"] != 5.0 {
		t.Errorf("told %v (%v)", said, err)
	}

	var view struct{ Total, Waiting int }

	windowGet(t, ts.URL+"/api/documents", &view)

	if view.Total+view.Waiting != 5 {
		t.Errorf("the list says %+v", view)
	}
}

func TestTheDocumentsPageSaysHowManyWait(t *testing.T) {
	for _, c := range []struct {
		language string
		waiting  int
		want     string
	}{
		{"en-GB", 5, "5 documents waiting to be read."},
		{"en-GB", 1, "1 document waiting to be read."},
		{"bg-BG", 5, "5 документа чакат да бъдат прочетени."},
		{"bg-BG", 1, "1 документ чака да бъде прочетен."},
		{"en-GB", 0, "No documents yet."},
	} {
		out := pageSays(t, c.language, nil, `
const all = {};
const node = (id) => all[id] || (all[id] = { id, style: {}, dataset: {}, value: '', textContent: '', hidden: false, classList: { add() {}, remove() {}, toggle() {}, contains: () => false },
    addEventListener() {}, setAttribute() {}, removeAttribute() {}, appendChild() {}, append() {}, querySelector: () => null, querySelectorAll: () => [], focus() {} });
const doc = { documentElement: { lang: 'en' }, body: node('body'), getElementById: node, querySelector: () => node('section'), querySelectorAll: () => [], createElement: () => node('new' + Math.random()), addEventListener() {} };
const view = { total: 0, reading: 0, waiting: `+fmt.Sprint(c.waiting)+`, paused: false, quiet: false, meaning: 'yes', documents: [] };
new Function('window', 'document', 'fetch', 'setInterval', 'clearInterval', 'requestAnimationFrame', 'FormData', `+string(mustJSON(t, readAsset(t, filepath.Join("js", "docs.js"))))+`)(
    { pnT: window.pnT, pnLang: window.pnLang, addEventListener() {}, matchMedia: () => ({ matches: false, addEventListener() {} }) }, doc,
    async () => ({ ok: true, status: 200, json: async () => view }), () => 1, () => {}, (f) => f(), class {});
setTimeout(() => process.stdout.write(JSON.stringify([all['docs-empty'].textContent, all['docs-count'].textContent, all['docs-state'].textContent])), 20);`)

		var got []string
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%s: %v", out, err)
		}

		if !strings.HasPrefix(got[0], c.want) || c.waiting > 0 && (got[1] != "" || got[2] != "") {
			t.Errorf("%s, %d waiting: %q", c.language, c.waiting, got)
		}
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()

	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return b
}

// A step that failed and was made good is said, and is not red.
func TestAStepMadeGoodIsNotRed(t *testing.T) {
	for language, want := range map[string]string{
		"en-GB": "did not work, done by a later step",
		"bg-BG": "не се получи, направи го по-късна стъпка",
	} {
		out := pageSays(t, language, []string{"transcript.js"}, `
const box = window.pnTranscript.steps([
    { tool: 'read_document', summary: 'Read [2]', summary_bg: 'Прочитане на [2]', failed: true, made_good: true, result: 'no such document' },
    { tool: 'read_document', summary: 'Read x', summary_bg: 'Прочитане на x', failed: true, result: 'no such document' }]);
process.stdout.write(JSON.stringify(box.children.map((row) => [row.className, row.children[0].children.map((c) => c.textContent).join('|')])));`)

		var got [][]string
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%s: %v", out, err)
		}

		if got[0][0] != "step" || !strings.Contains(got[0][1], want) || got[1][0] != "step failed" || strings.Contains(got[1][1], want) {
			t.Errorf("%q", got)
		}
	}
}
