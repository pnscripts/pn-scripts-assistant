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
 * The Memory screen (interface 2.0, step 3; memory.js). Its words exist in
 * both languages and every element it draws into is on the page; in node,
 * on the small stand-in document of shell_page_test.go, each fact says
 * where it came from, Forget takes it away with Undo, Correct sends the
 * person's words and says plainly when they cannot be kept, the waiting
 * facts are approved all at once, each action says only what the record
 * shows with Put back shown before it is done, and the right column lists
 * what the latest answer recalled and what this conversation can put back.
 */

func TestTheMemoryScreenHasEveryWordAndElement(t *testing.T) {
	script, err := assets.ReadFile("assets/js/memory.js")
	if err != nil {
		t.Fatal(err)
	}

	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	page, _ := assets.ReadFile("assets/index.html")

	keys := map[string]bool{}

	for _, m := range regexp.MustCompile(`T\('([a-z0-9.]+[A-Za-z0-9])'`).FindAllStringSubmatch(string(script), -1) {
		keys[m[1]] = true
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="(mem\.[A-Za-z0-9.]+|aside\.[A-Za-z]+)"`).FindAllStringSubmatch(string(page), -1) {
		keys[m[1]] = true
	}

	for _, key := range []string{"mem.pb.remove", "mem.pb.restore", "mem.exportedOne", "mem.exported"} {
		keys[key] = true
	}

	for key := range keys {
		line := regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'[^']+',\s*'[^']+'`)
		if !line.Match(i18n) {
			t.Errorf("i18n.js has no English and Bulgarian for %s", key)
		}
	}

	for _, m := range regexp.MustCompile(`el\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(string(script), -1) {
		if !strings.Contains(string(page), `id="`+m[1]+`"`) {
			t.Errorf("memory.js draws into #%s, which is not on the page", m[1])
		}
	}

	// "See the memory map" still grows the map (review, 06.12.2026).
	if !strings.Contains(string(page), `data-view="memory-map" data-i18n="cc.seeMap"`) {
		t.Error("See the memory map does not lead to the map")
	}

	if dash, _ := assets.ReadFile("assets/js/dashboard.js"); !strings.Contains(string(dash), "name === 'memory-map'") {
		t.Error("the map's own way in is gone")
	}

	if !strings.Contains(string(page), `<script src="/js/memory.js"></script>`) {
		t.Error("memory.js is not loaded")
	}

	// The memory map's card no longer stands in for the screen.
	if dash, _ := assets.ReadFile("assets/js/dashboard.js"); strings.Contains(string(dash), "name === 'memory'") {
		t.Error("asking for Memory still grows the map in place")
	}
}

func TestTheMemoryScreenDrawsFactsActionsAndTheColumn(t *testing.T) {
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
for (const id of `+string(idsJSON)+`) { const e = h(/list|facts|actions|aside-memory$|aside-undo$/.test(id) ? 'ul' : 'div', { id }); byId[id] = e; mem.appendChild(e); }
byId['mem-search'].value = '';
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.remove = function () { const p = this.parentNode; if (p) p.children = p.children.filter((c) => c !== this); this.parentNode = null; };
El.prototype.click = function () { fire(this, 'click', { target: this }); };
const chip = (group, attrs) => { const b = h('button', Object.assign({ class: 'mem-chip' }, attrs)); byId[group].appendChild(b); return b; };
const docsChip = chip('mem-from', { 'data-from': 'documents' });
const body = h('body', {}, section);
const document = { body, documentElement: h('html'), getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
const facts = [
    { id: 11, content: 'The lease renews every year on 18 December.', from: 'document', name: 'Lease.pdf', used: 6, created_at: '2026-11-14T10:00:00Z' },
    { id: 12, content: 'Answers in Bulgarian, short.', from: 'you', used: 0, created_at: '2026-11-20T10:00:00Z' } ];
const lessons = [
    { id: 5, content: 'The accountant wants the invoices by the 5th.', source: '', confidence: 'high', created_at: '2026-12-02T10:00:00Z' },
    { id: 6, content: 'Office Supply invoices on the last working day.', source: 'document:/docs/Office Supply.xlsx', confidence: 'high', created_at: '2026-12-02T10:00:00Z' } ];
const now = new Date().toISOString();
const actions = [
    { id: 41, tool: 'write_file', summary: 'Wrote /home/you/My Documents/notes.txt (3 lines)', outcome: 'done', at: now, taken_back: 'yes', undo: 'ready', file: 'notes.txt', decided_on: 'device' },
    { id: 42, tool: 'write_file', summary: 'Wrote notes', outcome: 'done', at: now, taken_back: 'yes', undo: 'later', file: 'old.txt' },
    { id: 43, tool: 'send_email', summary: 'Sent a letter', outcome: 'done', at: now, taken_back: 'no', leaves: true, decided_on: 'device' },
    { id: 44, tool: 'draft_reply', summary: 'Drafted a reply', outcome: 'done', at: now, draft: true },
    { id: 45, tool: 'read_file', summary: 'Read the contract', outcome: 'done', at: now, read_only: true },
    { id: 46, tool: 'remind_me', summary: 'Set a reminder', outcome: 'done', at: now },
    { id: 47, tool: 'edit_file', summary: 'Edited .ssh/config', outcome: 'done', at: now, taken_back: 'yes', undo: 'ready', file: 'config' } ];
const got = [];
const posted = [];
const reply = (status, body) => ({ ok: status < 400, status, json: async () => body });
let correctOK = false;
const fetch = async (url, init) => {
    if (init && init.method === 'POST') {
        posted.push(url + ' ' + (init.body || ''));
        if (url.endsWith('/correct')) return correctOK ? reply(200, { id: 99, replaced: 11 }) : reply(503, { error: 'no model' });
        if (url === '/api/memory/putback' && init.body.includes('47')) return reply(403, { error: 'protected', why: 'protected' });
        if (url === '/api/memory/facts/99/back') return reply(409, { error: 'only something forgotten here can be brought back' });
        if (url === '/api/memory/export') return reply(200, { path: '/home/you/Documents/Memory.md', name: 'Memory.md', facts: 2 });
        return reply(200, {});
    }
    got.push(url);
    if (url === '/api/lessons') return reply(200, lessons);
    if (url.startsWith('/api/memory/facts?ids=')) {
        const ids = url.split('=')[1].split(',').map(Number);
        const all = facts.concat([{ id: 99, content: 'The lease renews on 18 December each year.', from: 'you', used: 0, created_at: now }]);
        return reply(200, { facts: all.filter((f) => ids.includes(f.id)), total: 3, matching: 1 });
    }
    // A slow first search and a quick second one: the second is drawn.
    if (url.includes('q=slow')) return reply(200, { facts: [facts[0]], total: 2, matching: 1 });
    if (url.includes('q=slo')) { await new Promise((r) => setTimeout(r, 60)); return reply(200, { facts: [facts[1]], total: 2, matching: 1 }); }
    if (url.startsWith('/api/memory/facts')) return reply(200, { facts, total: 2, matching: 2 });
    if (url.startsWith('/api/memory/actions')) return reply(200, { actions });
    if (url.startsWith('/api/memory/putback?deed=')) return reply(200, { file: 'notes.txt', new: false, at: now, changed_since: url.endsWith('=41') });
    return reply(404, {});
};
const winListeners = {};
let lang = 'en';
const window = { pnT: (k, v) => k + (v ? JSON.stringify(v) : ''), pnLang: () => lang,
    addEventListener(type, fn) { (winListeners[type] = winListeners[type] || []).push(fn); },
    matchMedia: () => ({ matches: false }), pnConversationId: () => 7,
    pnOpenSource: (where) => { posted.push('open ' + where); } };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 8; i++) await tick(); };
(async () => {
    new Function('window', 'document', 'fetch', code)(window, document, fetch);
    const out = {};
    window.pnMemoryScreen.refresh();
    await settle();
    const rows = byId['mem-facts'].querySelectorAll('li');
    out.facts = rows.map((r) => r.textContent);
    out.count = byId['mem-count'].textContent;
    out.exportHidden = byId['mem-export'].hidden;
    out.waitingTitle = byId['mem-waiting-title'].textContent;
    out.waitingHidden = byId['mem-waiting'].hidden;
    out.lessons = byId['mem-waiting-list'].querySelectorAll('li').map((l) => l.textContent);
    const acts = byId['mem-actions'].querySelectorAll('li');
    out.actions = acts.map((a) => ({ text: a.textContent, buttons: a.querySelectorAll('button').map((b) => b.textContent),
        bad: a.querySelectorAll('span').some((s) => s.classList.contains('is-bad')) }));
    // Forget, then Undo.
    rows[1].querySelectorAll('button')[1].click();
    await settle();
    out.afterForget = byId['mem-facts'].querySelectorAll('li').length;
    out.toast = byId['mem-toast'].hidden ? '' : byId['mem-toast-text'].textContent;
    out.focusUndo = focused === byId['mem-toast-undo'];
    byId['mem-toast-undo'].click();
    await settle();
    // Correct: the person's words go; a refusal is said plainly.
    const first = byId['mem-facts'].querySelectorAll('li')[0];
    first.querySelectorAll('button')[0].click();
    const form = first.querySelectorAll('form')[0];
    out.formOpen = !form.hidden;
    form.querySelectorAll('textarea')[0].value = 'The lease renews on 18 December each year.';
    fire(form, 'submit');
    await settle();
    out.correctSaid = first.querySelectorAll('p').map((p) => p.textContent).join('|');
    // Approve all the waiting facts.
    byId['mem-accept-all'].click();
    await settle();
    // Put back: said first, then done; a protected file is refused in words.
    const ready = byId['mem-actions'].querySelectorAll('li')[0];
    ready.querySelectorAll('button')[0].click();
    await settle();
    out.plan = ready.querySelectorAll('div').filter((d) => d.classList.contains('mem-plan')).map((d) => d.hidden ? '' : d.textContent).join('');
    out.postedBeforeYes = posted.filter((p) => p.startsWith('/api/memory/putback')).length;
    ready.querySelectorAll('div').filter((d) => d.classList.contains('mem-plan'))[0].querySelectorAll('button')[0].click();
    await settle();
    const guarded = byId['mem-actions'].querySelectorAll('li').find((li) => li.dataset.id === '47');
    guarded.querySelectorAll('button')[0].click();
    await settle();
    guarded.querySelectorAll('div').filter((d) => d.classList.contains('mem-plan'))[0].querySelectorAll('button')[0].click();
    await settle();
    out.protectedSaid = guarded.querySelectorAll('p').map((p) => p.textContent).join('|');
    // Two searches: the later one is drawn, whatever answers first.
    byId['mem-search'].value = 'slo';
    const slow = window.pnMemoryScreen.facts();
    byId['mem-search'].value = 'slow';
    await window.pnMemoryScreen.facts();
    await slow;
    out.searched = byId['mem-facts'].querySelectorAll('li').map((l) => l.dataset.id);
    byId['mem-search'].value = '';
    // A filter asks the server again.
    docsChip.click();
    fire(byId['mem-from'], 'click', { target: docsChip });
    await settle();
    // Writing out.
    byId['mem-export'].click();
    await settle();
    out.written = byId['mem-written'].hidden ? '' : byId['mem-written-said'].textContent;
    // The right column: the latest answer recalled fact 11.
    for (const fn of winListeners['pn-sources'] || []) fn({ detail: [{ n: 3, kind: 'memory', fact_id: 12 }, { n: 1, kind: 'memory', fact_id: 11 }, { n: 2, kind: 'document' }] });
    await settle();
    out.asideMemory = byId['aside-memory-block'].hidden ? '' : byId['aside-memory'].textContent;
    out.asideUndo = byId['aside-undo-block'].hidden ? [] : byId['aside-undo'].querySelectorAll('li').map((l) => l.dataset.id);
    // Corrected in the column: the corrected fact stays there.
    correctOK = true;
    const inAside = byId['aside-memory'].querySelectorAll('li')[0];
    inAside.querySelectorAll('button')[0].click();
    inAside.querySelectorAll('form')[0].querySelectorAll('textarea')[0].value = 'The lease renews on 18 December each year.';
    fire(inAside.querySelectorAll('form')[0], 'submit');
    await settle();
    out.asideCorrected = byId['aside-memory'].textContent;
    // Forgotten in the column: said there, with Undo.
    byId['aside-memory'].querySelectorAll('li')[0].querySelectorAll('button')[1].click();
    await settle();
    out.asideForgot = byId['aside-memory'].textContent;
    out.asideFocus = focused && focused.textContent;
    // Its Undo refused: said in words where it was pressed.
    focused.click();
    await settle();
    out.asideUndoRefused = byId['aside-memory'].textContent;
    // A turn that wrote a file and cited nothing still refreshes the column.
    const before = got.length;
    for (const fn of winListeners['pn-answered'] || []) fn();
    await settle();
    out.answeredRead = got.slice(before).some((u) => u.startsWith('/api/memory/actions'));
    // In Bulgarian a fact the program wrote is said in Bulgarian, also where
    // it is corrected, and saved unchanged it is not a correction.
    lang = 'bg';
    const said = window.pnMemory.factRow({ id: 70, content: 'IN ENGLISH', content_bg: 'НА БЪЛГАРСКИ', from: 'document', name: 'a.txt', used: 0, created_at: now });
    said.querySelectorAll('button')[0].click();
    out.inBulgarian = said.textContent + '|' + said.querySelectorAll('textarea')[0].value;
    const sent = posted.length;
    fire(said.querySelectorAll('form')[0], 'submit');
    await settle();
    out.sentUnchanged = posted.length - sent;
    out.standsAs = ['waiting', 'approved'].map((o) => window.pnMemory.actionLine({ outcome: o }).text).join('|');
    out.got = got;
    out.posted = posted;
    process.stdout.write(JSON.stringify(out));
    process.exit(0);
})().catch((e) => { process.stdout.write(JSON.stringify({ error: String(e.stack) })); });
`), 0o644)

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}

	var got struct {
		Error         string   `json:"error"`
		InBulgarian   string   `json:"inBulgarian"`
		SentUnchanged int      `json:"sentUnchanged"`
		StandsAs      string   `json:"standsAs"`
		Facts         []string `json:"facts"`
		Count         string   `json:"count"`
		WaitingTitle  string   `json:"waitingTitle"`
		WaitingHidden bool     `json:"waitingHidden"`
		ExportHidden  bool     `json:"exportHidden"`
		Lessons       []string `json:"lessons"`
		Actions       []struct {
			Text    string   `json:"text"`
			Buttons []string `json:"buttons"`
			Bad     bool     `json:"bad"`
		} `json:"actions"`
		AfterForget      int      `json:"afterForget"`
		Toast            string   `json:"toast"`
		FormOpen         bool     `json:"formOpen"`
		CorrectSaid      string   `json:"correctSaid"`
		Plan             string   `json:"plan"`
		PostedBeforeYes  int      `json:"postedBeforeYes"`
		ProtectedSaid    string   `json:"protectedSaid"`
		Written          string   `json:"written"`
		AsideMemory      string   `json:"asideMemory"`
		AsideUndo        []string `json:"asideUndo"`
		FocusUndo        bool     `json:"focusUndo"`
		Searched         []string `json:"searched"`
		AsideCorrected   string   `json:"asideCorrected"`
		AsideForgot      string   `json:"asideForgot"`
		AsideFocus       string   `json:"asideFocus"`
		AnsweredRead     bool     `json:"answeredRead"`
		AsideUndoRefused string   `json:"asideUndoRefused"`
		Got              []string `json:"got"`
		Posted           []string `json:"posted"`
	}

	if err := json.Unmarshal(out, &got); err != nil || got.Error != "" {
		t.Fatalf("%v %s", err, out)
	}

	posted := strings.Join(got.Posted, "\n")

	// Each fact says where it came from, when, and how often it was used.
	if !strings.Contains(got.InBulgarian, "НА БЪЛГАРСКИ") || !strings.HasSuffix(got.InBulgarian, "|НА БЪЛГАРСКИ") ||
		strings.Contains(got.InBulgarian, "IN ENGLISH") || got.SentUnchanged != 0 {
		t.Errorf("a fact in Bulgarian: %q, sent %d", got.InBulgarian, got.SentUnchanged)
	}

	if got.StandsAs != "mem.a.waiting|outcome.approved" {
		t.Errorf("how a question stands: %q", got.StandsAs)
	}

	if len(got.Facts) != 2 || !strings.Contains(got.Facts[0], `mem.from.document{"name":"Lease.pdf"} · 14.11.2026 · mem.used{"n":6}`) ||
		!strings.Contains(got.Facts[1], "mem.from.you · 20.11.2026") || strings.Contains(got.Facts[1], "mem.used") {
		t.Errorf("facts %q", got.Facts)
	}

	if got.Count != `mem.count{"n":2}` {
		t.Errorf("count %q", got.Count)
	}

	if got.ExportHidden {
		t.Error("with facts known, Write out the memory is hidden")
	}

	if got.WaitingHidden || got.WaitingTitle != `mem.waiting{"n":2}` || !strings.Contains(got.Lessons[1], `mem.fromDoc{"name":"Office Supply.xlsx"}`) ||
		!strings.Contains(got.Lessons[0], "mem.from.conversation") {
		t.Errorf("waiting %q %q", got.WaitingTitle, got.Lessons)
	}

	// Each action says only what the record shows, with its one button.
	want := []struct {
		has     []string
		buttons string
		bad     bool
	}{
		{[]string{"Wrote notes.txt (3 lines)", "notes.txt · mem.a.canUndo · mem.a.phone"}, "mem.putBack", false},
		{[]string{"old.txt · mem.a.later"}, "", false},
		{[]string{"mem.a.cannotUndo", "mem.a.phone"}, "", true},
		{[]string{"mem.a.draft"}, "mem.a.open", false},
		{[]string{"mem.a.readOnly"}, "", false},
		{[]string{"Set a reminder"}, "", false},
	}

	for i, w := range want {
		a := got.Actions[i]

		for _, has := range w.has {
			if !strings.Contains(a.Text, has) {
				t.Errorf("action %d %q lacks %q", i, a.Text, has)
			}
		}

		if strings.Join(a.Buttons, ",") != w.buttons || a.Bad != w.bad {
			t.Errorf("action %d: buttons %v bad %v", i, a.Buttons, a.Bad)
		}
	}

	if strings.Contains(got.Actions[5].Text, "mem.a.readOnly") {
		t.Error("a reminder is said to have changed nothing")
	}

	if got.AfterForget != 1 || !strings.Contains(got.Toast, "mem.forgot") ||
		!strings.Contains(posted, "/api/memory/facts/12/forget") || !strings.Contains(posted, "/api/memory/facts/12/back") {
		t.Errorf("forget and undo: %d %q\n%s", got.AfterForget, got.Toast, posted)
	}

	if !got.FocusUndo {
		t.Error("after Forget the focus is not on Undo")
	}

	if strings.Join(got.Searched, ",") != "11" {
		t.Errorf("an older search was drawn over a newer one: %v", got.Searched)
	}

	if !strings.Contains(got.Plan, "mem.pb.changedSince") {
		t.Errorf("a file changed since is not said in the plan: %q", got.Plan)
	}

	if !strings.Contains(got.AsideCorrected, "The lease renews on 18 December each year.") {
		t.Errorf("a fact corrected in the column left it: %q", got.AsideCorrected)
	}

	if !strings.Contains(got.AsideForgot, "mem.forgotShort") || got.AsideFocus != "mem.undo" {
		t.Errorf("forgotten in the column: %q, focus %q", got.AsideForgot, got.AsideFocus)
	}

	if !strings.Contains(got.AsideUndoRefused, "only something forgotten here can be brought back") {
		t.Errorf("a refused Undo in the column said nothing: %q", got.AsideUndoRefused)
	}

	if !got.AnsweredRead {
		t.Error("an answer did not refresh what can be put back")
	}

	if !got.FormOpen || !strings.Contains(posted, `/api/memory/facts/11/correct {"text":"The lease renews on 18 December each year."}`) ||
		!strings.Contains(got.CorrectSaid, "mem.noMeaning") {
		t.Errorf("correct: %v %q", got.FormOpen, got.CorrectSaid)
	}

	if !strings.Contains(posted, "/api/lessons/5/accept") || !strings.Contains(posted, "/api/lessons/6/accept") {
		t.Errorf("approve all: %s", posted)
	}

	if got.PostedBeforeYes != 0 || !strings.Contains(got.Plan, `mem.pb.restore{"file":"notes.txt"`) ||
		!strings.Contains(posted, `/api/memory/putback {"deed":41}`) {
		t.Errorf("put back: plan %q, posted before the yes %d\n%s", got.Plan, got.PostedBeforeYes, posted)
	}

	if !strings.Contains(got.ProtectedSaid, "mem.pb.protected") {
		t.Errorf("a protected file: %q", got.ProtectedSaid)
	}

	if !strings.Contains(strings.Join(got.Got, " "), "/api/memory/facts?from=documents") {
		t.Errorf("the filter did not ask again: %v", got.Got)
	}

	if !strings.Contains(got.Written, `"name":"Memory.md"`) || !strings.Contains(got.Written, `"folder":"/home/you/Documents"`) {
		t.Errorf("written %q", got.Written)
	}

	if !strings.HasPrefix(got.AsideMemory, "The lease renews every year") || !strings.Contains(got.AsideMemory, "Answers in Bulgarian") || strings.Join(got.AsideUndo, ",") != "41,47" ||
		!strings.Contains(strings.Join(got.Got, " "), "/api/memory/actions?kind=files&conversation=7") {
		t.Errorf("the column: %q %v %v", got.AsideMemory, got.AsideUndo, got.Got)
	}
}
