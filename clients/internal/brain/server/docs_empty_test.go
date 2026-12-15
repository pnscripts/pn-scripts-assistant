package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

/*
 * Documents with nothing in it yet (interface 2.0 audit, 15.12.2026). On a
 * phone, where there is no drop zone, the empty line said to drop files
 * "above"; Pause and Read again stood there with nothing to pause or read;
 * and the reading pane drew an empty band and "Choose a document" under a
 * list with no documents to choose.
 */
func TestTheDocumentsScreenWithNothingInItYet(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	page, _ := assets.ReadFile("assets/index.html")
	src, _ := assets.ReadFile("assets/js/docs.js")
	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	css, _ := assets.ReadFile("assets/css/console.css")

	if !regexp.MustCompile(`'docs\.emptyNarrow': \[\s*'[^']+',\s*'[^']+'`).Match(i18n) {
		t.Error("i18n.js has no English and Bulgarian for docs.emptyNarrow")
	}

	if !strings.Contains(string(css), `.docs-view:has(> #docs-pick:not([hidden])) { display: none; }`) {
		t.Error("on a phone the reading pane is drawn with no document chosen")
	}

	// The buttons' box is a flex box, which beats the hidden attribute.
	if !strings.Contains(string(css), `.docs-bar-btns[hidden] { display: none; }`) {
		t.Error("Pause and Read again stay on screen when hidden")
	}

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "docs.js"), src, 0o644)

	start := strings.Index(string(page), `<section class="view view-docs"`)
	end := strings.Index(string(page)[start:], "\n        </section>\n") + start
	var ids []string
	for _, m := range regexp.MustCompile(`id="([a-z0-9-]+)"`).FindAllStringSubmatch(string(page)[start:end], -1) {
		ids = append(ids, m[1])
	}

	idsJSON, _ := json.Marshal(ids)

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const code = fs.readFileSync(path.join(process.argv[2], 'docs.js'), 'utf8');
const narrowNow = process.argv[3] === 'narrow';
const byId = {};
const section = h('section', { class: 'view', 'data-view': 'documents' });
for (const id of `+string(idsJSON)+`) { const e = h(id === 'docs-list' || id === 'docs-found' ? 'ul' : 'div', { id }); byId[id] = e; section.appendChild(e); }
El.prototype.scrollIntoView = function () {};
Object.defineProperty(El.prototype, 'style', { get() { return this._style || (this._style = {}); } });
const body = h('body', {}, section);
const document = { body, documentElement: h('html'), getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t), createTextNode: (t) => { const e = h('#text'); e.text = String(t); return e; } };
const overview = { total: 0, reading: 0, waiting: 0, paused: false, quiet: false, meaning: 'yes', documents: [] };
const fetch = async () => ({ ok: true, status: 200, json: async () => overview });
const window = { pnT: (k) => k, pnLang: () => 'en', addEventListener() {},
    matchMedia: () => ({ matches: narrowNow, addEventListener() {} }), pnBusy: () => false };
const tick = () => new Promise((r) => setTimeout(r, 0));
(async () => {
    new Function('window', 'document', 'fetch', 'setInterval', 'clearInterval', 'requestAnimationFrame', 'FormData', code)(
        window, document, fetch, () => 1, () => {}, (f) => f(), class {});
    for (let i = 0; i < 5; i++) await tick();
    process.stdout.write(JSON.stringify({ empty: byId['docs-empty'].textContent, emptyShown: !byId['docs-empty'].hidden,
        buttonsShown: !byId['docs-bar-btns'].hidden }));
})().catch((e) => { process.stdout.write(JSON.stringify({ error: String(e.stack) })); });
`), 0o644)

	for _, c := range []struct{ width, key string }{{"wide", "docs.empty"}, {"narrow", "docs.emptyNarrow"}} {
		out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir, c.width).CombinedOutput()
		if err != nil {
			t.Fatalf("node: %v\n%s", err, out)
		}

		var got struct {
			Error        string `json:"error"`
			Empty        string `json:"empty"`
			EmptyShown   bool   `json:"emptyShown"`
			ButtonsShown bool   `json:"buttonsShown"`
		}

		if err := json.Unmarshal(out, &got); err != nil || got.Error != "" {
			t.Fatalf("%v %s", err, out)
		}

		if !got.EmptyShown || got.Empty != c.key {
			t.Errorf("%s: the empty line says %q, want %s", c.width, got.Empty, c.key)
		}

		if got.ButtonsShown {
			t.Errorf("%s: Pause and Read again are shown with no documents", c.width)
		}
	}
}
