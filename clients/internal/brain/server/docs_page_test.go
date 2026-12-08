package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/brain"
)

/*
 * The Documents screen (interface 2.0, step 2; docs.js). Its words exist in
 * both languages, every element it draws into is on the page, and in node,
 * on the small stand-in document of shell_page_test.go, it draws each state
 * in plain words with its one action, lights the places an answer cited,
 * and offers no button for what the program cannot do.
 */

func TestTheDocumentsScreenHasEveryWordAndElement(t *testing.T) {
	script, err := assets.ReadFile("assets/js/docs.js")
	if err != nil {
		t.Fatal(err)
	}

	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	page, _ := assets.ReadFile("assets/index.html")

	keys := map[string]bool{}

	for _, m := range regexp.MustCompile(`T\('([a-z0-9.]+[A-Za-z0-9])'`).FindAllStringSubmatch(string(script), -1) {
		keys[m[1]] = true
	}

	// The keys made from a state or an outcome.
	for _, state := range []string{brain.DocReady, brain.DocReading, brain.DocRecognising, brain.DocScan, brain.DocEmpty, brain.DocLocked, brain.DocUnreadable, "paused"} {
		keys["docs.s."+state] = true
	}

	for _, state := range []string{brain.DocScan, brain.DocRecognising, brain.DocLocked, brain.DocUnreadable, brain.DocEmpty, "noReader", "failed"} {
		keys["docs.p."+state] = true
	}

	keys["docs.d.noReader"] = true

	for key := range keys {
		line := regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'[^']+',\s*'[^']+'`)
		if !line.Match(i18n) {
			t.Errorf("i18n.js has no English and Bulgarian for %s", key)
		}
	}

	for _, m := range regexp.MustCompile(`el\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(string(script), -1) {
		if !strings.Contains(string(page), `id="`+m[1]+`"`) {
			t.Errorf("docs.js draws into #%s, which is not on the page", m[1])
		}
	}

	if !strings.Contains(string(page), `<script src="/js/docs.js"></script>`) {
		t.Error("docs.js is not loaded")
	}
}

func TestTheDocumentsScreenDrawsStatesAndCitedPlaces(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, err := assets.ReadFile("assets/js/docs.js")
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(dir, "docs.js"), src, 0o644)

	page, _ := assets.ReadFile("assets/index.html")
	start := strings.Index(string(page), `<section class="view view-docs"`)
	end := strings.Index(string(page)[start:], "\n        </section>\n") + start
	ids := regexp.MustCompile(`id="([a-z0-9-]+)"`).FindAllStringSubmatch(string(page)[start:end], -1)

	var list []string
	for _, m := range ids {
		list = append(list, m[1])
	}

	idsJSON, _ := json.Marshal(list)

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const code = fs.readFileSync(path.join(process.argv[2], 'docs.js'), 'utf8');
const byId = {};
const section = h('section', { class: 'view', 'data-view': 'documents' });
for (const id of `+string(idsJSON)+`) { const e = h(id === 'docs-list' || id === 'docs-found' ? 'ul' : 'div', { id }); byId[id] = e; section.appendChild(e); }
El.prototype.scrollIntoView = function () {};
Object.defineProperty(El.prototype, 'style', { get() { return this._style || (this._style = {}); } });
El.prototype.click = function () { fire(this, 'click'); };
const body = h('body', {}, section);
const document = { body, documentElement: h('html'), getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t), createTextNode: (t) => { const e = h('#text'); e.text = String(t); return e; } };
const dir = '/home/you/knowledge';
const overview = { total: 5, reading: 1, waiting: 0, paused: false, quiet: false, meaning: 'yes', documents: [
    { path: dir + '/handbook.pdf', name: 'handbook.pdf', folder: '', state: 'reading', percent: 68, pages: 6, passages: 9 },
    { path: dir + '/q3.xlsx', name: 'q3.xlsx', folder: '', state: 'locked', percent: 0, pages: 0, passages: 0 },
    { path: dir + '/scan.pdf', name: 'scan.pdf', folder: '', state: 'scan', percent: 0, pages: 0, passages: 0 },
    { path: dir + '/c/lease.pdf', name: 'lease.pdf', folder: 'c', state: 'ready', percent: 0, pages: 4, passages: 3 },
    { path: dir + '/odd.docx', name: 'odd.docx', folder: '', state: 'unreadable', percent: 0, pages: 0, passages: 0 } ] };
const text = { passages: [ { n: 1, page: 1, text: 'Clause 1.\nThe parties.' }, { n: 2, page: 3, text: '7.2. It renews\non 18 December.\n\n7.3. Notice of 30 days.' }, { n: 3, page: 4, text: 'Clause 8.' } ] };
const posted = [];
const fetch = async (url, init) => {
    if (init && init.method === 'POST') { posted.push(url + ' ' + init.body); return { ok: true, status: 200, json: async () => ({}) }; }
    if (url.startsWith('/api/documents/text')) return { ok: true, status: 200, json: async () => text };
    return { ok: true, status: 200, json: async () => overview };
};
const asked = [];
const window = { pnT: (k, v) => k + (v ? JSON.stringify(v) : ''), pnLang: () => 'en', addEventListener() {},
    matchMedia: () => ({ matches: false }),
    pnAsk: async (msg) => { asked.push(msg); return { reply: 'It renews on 18 December [2].', sources: [{ n: 1, where: dir + '/c/lease.pdf', page: 1, passage: 1, cited: false }, { n: 2, where: dir + '/c/lease.pdf', page: 3, passage: 2, cited: true }] }; },
    pnBusy: () => false };
const tick = () => new Promise((r) => setTimeout(r, 0));
(async () => {
    new Function('window', 'document', 'fetch', 'setInterval', 'clearInterval', 'requestAnimationFrame', 'FormData', code)(
        window, document, fetch, () => 1, () => {}, (f) => f(), class {});
    for (let i = 0; i < 5; i++) await tick();
    const rows = byId['docs-list'].querySelectorAll('li');
    const out = { rows: rows.map((r) => r.dataset.state + ':' + r.querySelectorAll('button').length) };
    out.reading = rows[0].textContent;
    out.scan = rows[2].textContent;
    out.count = byId['docs-count'].textContent;
    // Recognise on the scan posts its path.
    rows[2].querySelectorAll('button')[1].click();
    for (let i = 0; i < 5; i++) await tick();
    out.posted = posted.slice();
    // The lease, then a question: the cited passage is lit, the answer's mark says its page.
    window.pnDocs.select(dir + '/c/lease.pdf');
    for (let i = 0; i < 5; i++) await tick();
    out.paragraphs = byId['docs-text'].querySelectorAll('div').map((d) => d.querySelectorAll('p').map((p) => p.textContent));
    byId['docs-question'].value = 'When does it renew?';
    fire(byId['docs-ask'], 'submit');
    for (let i = 0; i < 5; i++) await tick();
    out.asked = asked;
    out.lit = byId['docs-text'].querySelectorAll('div').filter((d) => d.classList.contains('is-lit')).map((d) => d.dataset.n);
    out.marks = byId['docs-answer'].querySelectorAll('button').map((b) => b.textContent);
    out.where = byId['docs-where'].textContent;
    // A locked file: said, with no button.
    window.pnDocs.select(dir + '/q3.xlsx');
    for (let i = 0; i < 3; i++) await tick();
    out.locked = byId['docs-problem'].textContent;
    out.lockedButtons = byId['docs-problem'].querySelectorAll('button').length;
    out.lockedAsk = !byId['docs-qa'].hidden || !byId['docs-ask-open'].hidden;
    process.stdout.write(JSON.stringify(out));
})().catch((e) => { process.stdout.write(JSON.stringify({ error: String(e.stack) })); });
`), 0o644)

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}

	var got struct {
		Error         string     `json:"error"`
		Rows          []string   `json:"rows"`
		Reading       string     `json:"reading"`
		Scan          string     `json:"scan"`
		Count         string     `json:"count"`
		Posted        []string   `json:"posted"`
		Paragraphs    [][]string `json:"paragraphs"`
		Asked         []string   `json:"asked"`
		Lit           []string   `json:"lit"`
		Marks         []string   `json:"marks"`
		Where         string     `json:"where"`
		Locked        string     `json:"locked"`
		LockedButtons int        `json:"lockedButtons"`
		LockedAsk     bool       `json:"lockedAsk"`
	}

	if err := json.Unmarshal(out, &got); err != nil || got.Error != "" {
		t.Fatalf("%v %s", err, out)
	}

	// Each row opens its document; only the scan has a second button.
	if strings.Join(got.Rows, " ") != "reading:1 locked:1 scan:2 ready:1 unreadable:1" {
		t.Errorf("rows %v", got.Rows)
	}

	if !strings.Contains(got.Reading, "docs.s.reading") || !strings.Contains(got.Reading, "68%") {
		t.Errorf("the document being read: %q", got.Reading)
	}

	if !strings.Contains(got.Scan, "docs.n.scan") || !strings.Contains(got.Scan, "docs.recognise") {
		t.Errorf("the scan: %q", got.Scan)
	}

	if got.Count != `docs.many{"n":5}` {
		t.Errorf("count %q", got.Count)
	}

	if len(got.Posted) != 1 || !strings.Contains(got.Posted[0], `/api/documents/recognise {"path":"/home/you/knowledge/scan.pdf"}`) {
		t.Errorf("posted %v", got.Posted)
	}

	// A PDF's lines are joined into its paragraphs again.
	if len(got.Paragraphs) != 3 || strings.Join(got.Paragraphs[1], "|") != "7.2. It renews on 18 December.|7.3. Notice of 30 days." {
		t.Errorf("paragraphs %q", got.Paragraphs)
	}

	if len(got.Asked) != 1 || got.Asked[0] != "When does it renew?\n"+`att.line{"path":"/home/you/knowledge/c/lease.pdf"}` {
		t.Errorf("asked %q", got.Asked)
	}

	if strings.Join(got.Lit, ",") != "2" || len(got.Marks) != 1 || got.Marks[0] != `sources.page{"n":3}` {
		t.Errorf("lit %v, marks %v", got.Lit, got.Marks)
	}

	if !strings.Contains(got.Where, `docs.pageOf{"n":3,"of":4}`) {
		t.Errorf("where %q", got.Where)
	}

	// Nothing to ask about a file that holds nothing yet.
	if got.LockedAsk {
		t.Error("a locked file offers a question about it")
	}

	if !strings.Contains(got.Locked, "docs.p.locked") || got.LockedButtons != 0 {
		t.Errorf("locked: %q, %d buttons", got.Locked, got.LockedButtons)
	}
}
