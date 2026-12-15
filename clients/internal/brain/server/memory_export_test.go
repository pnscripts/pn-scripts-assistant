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
 * "Write it out" follows what is known as the list does (review 15.12.2026,
 * finding 11): forgetting the last fact takes the row away without drawing
 * the list again, and the button stayed, offering to write out nothing.
 * Undo brings the fact and the button back.
 */
func TestTheExportFollowsForgetAndUndoWithoutARedraw(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, err := assets.ReadFile("assets/js/memory.js")
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(dir, "memory.js"), src, 0o644)

	page, _ := assets.ReadFile("assets/index.html")
	start := strings.Index(string(page), `<section class="view view-mem"`)
	end := strings.Index(string(page)[start:], "\n        </section>\n") + start
	ids := regexp.MustCompile(`id="([a-z0-9-]+)"`).FindAllStringSubmatch(string(page)[start:end], -1)

	var list []string
	for _, m := range ids {
		list = append(list, m[1])
	}

	idsJSON, _ := json.Marshal(append(list, "aside-memory", "aside-memory-block", "aside-undo", "aside-undo-block"))

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const code = fs.readFileSync(path.join(process.argv[2], 'memory.js'), 'utf8');
const byId = {};
const mem = h('div', { class: 'mem' });
const section = h('section', { class: 'view', 'data-view': 'memory' }, h('div', { class: 'mem-tabs' }), mem);
for (const id of `+string(idsJSON)+`) { const e = h(/list|facts|actions|aside-memory$|aside-undo$/.test(id) ? 'ul' : 'div', { id }); e.hidden = true; byId[id] = e; mem.appendChild(e); }
byId['mem-search'].value = '';
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.remove = function () { const p = this.parentNode; if (p) p.children = p.children.filter((c) => c !== this); this.parentNode = null; };
El.prototype.click = function () { fire(this, 'click', { target: this }); };
const chip = (group, attrs) => { const b = h('button', Object.assign({ class: 'mem-chip' }, attrs)); byId[group].appendChild(b); return b; };
const allChip = chip('mem-kinds', { 'data-kind': '' });
const filesChip = chip('mem-kinds', { 'data-kind': 'files' });
const body = h('body', {}, section);
const document = { body, documentElement: h('html'), getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
const reply = (status, body) => ({ ok: status < 400, status, json: async () => body });
let actionsFail = false;
let known = [{ id: 5, content: 'The lease renews in December.', from: 'you', used: 0, created_at: new Date().toISOString() }];
const reads = [];
const fetch = async (url, init) => {
    if (init && init.method === 'POST') {
        if (url.endsWith('/forget')) known = [];
        if (url.endsWith('/back')) known = [{ id: 5, content: 'The lease renews in December.', from: 'you', used: 0, created_at: new Date().toISOString() }];
        return reply(200, {});
    }
    if (url === '/api/lessons') return reply(200, []);
    if (url.startsWith('/api/memory/facts')) { reads.push(url); return reply(200, { facts: known, total: known.length, matching: known.length }); }
    if (url.startsWith('/api/memory/actions')) return actionsFail ? reply(500, { error: 'the record cannot be read' }) : reply(200, { actions: [] });
    return reply(404, {});
};
const window = { pnT: (k, v) => k + (v ? JSON.stringify(v) : ''), pnLang: () => 'en',
    addEventListener() {}, matchMedia: () => ({ matches: false }), pnConversationId: () => 7 };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 8; i++) await tick(); };
(async () => {
    new Function('window', 'document', 'fetch', code)(window, document, fetch);
    const out = {};
    window.pnMemoryScreen.refresh();
    await settle();
    out.withOne = byId['mem-export'].hidden;
    const before = reads.length;
    byId['mem-facts'].querySelectorAll('li')[0].querySelectorAll('button')[1].click();
    await settle();
    out.redrawn = reads.length - before;
    out.afterForget = byId['mem-export'].hidden;
    byId['mem-toast-undo'].click();
    await settle();
    out.afterUndo = byId['mem-export'].hidden;
    console.log(JSON.stringify(out));
    process.exit(0); // the toast's timer would hold node for fifteen seconds
})().catch((e) => console.log(JSON.stringify({ error: String(e && e.stack || e) })));
`), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	var got struct {
		WithOne, AfterForget, AfterUndo bool
		Redrawn                         int
		Error                           string
	}

	if err := json.Unmarshal(raw, &got); err != nil || got.Error != "" {
		t.Fatalf("%v %s\n%s", err, got.Error, raw)
	}

	if got.WithOne || !got.AfterForget || got.AfterUndo {
		t.Errorf("export hidden: with one fact %v, after forgetting it %v, after undo %v; want false, true, false", got.WithOne, got.AfterForget, got.AfterUndo)
	}

	if got.Redrawn != 0 {
		t.Errorf("forgetting asked for the list again (%d reads)", got.Redrawn)
	}
}
