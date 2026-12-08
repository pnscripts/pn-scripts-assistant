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
 * The System screen (interface 2.0, step 8; system.js). Its words exist in
 * both languages and every element it draws into is on the page; in node,
 * on the small stand-in document of shell_page_test.go: the groups with
 * their profiles, state and use; each connection in one state with its one
 * action, Approve showing what runs before the yes is sent; the models in
 * words; what other programs may ask, said truthfully as the switches
 * stand; connecting Claude Code only after the line was shown; and a page
 * that is not the window shown what is on and no switch at all.
 */

func TestTheSystemScreenHasEveryWordAndElement(t *testing.T) {
	script, err := assets.ReadFile("assets/js/system.js")
	if err != nil {
		t.Fatal(err)
	}

	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	page, _ := assets.ReadFile("assets/index.html")

	keys := map[string]bool{}

	for _, m := range regexp.MustCompile(`'((?:sys2|org|con|extras|prof|desk|out|day)\.[a-zA-Z0-9.]*[a-zA-Z0-9])'`).FindAllStringSubmatch(string(script), -1) {
		keys[m[1]] = true
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="(sys2\.[A-Za-z0-9.]+)"`).FindAllStringSubmatch(string(page), -1) {
		keys[m[1]] = true
	}

	for _, id := range []string{"development", "originality", "books", "study", "subtitles", "pictures", "computer", "browser", "admin"} {
		keys["extras.g."+id+".name"] = true
	}

	if len(keys) < 100 {
		t.Fatalf("only %d keys found", len(keys))
	}

	for key := range keys {
		line := regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'(?:[^'\\]|\\.)+',\s*'(?:[^'\\]|\\.)+'`)
		if !line.Match(i18n) {
			t.Errorf("i18n.js has no English and Bulgarian for %s", key)
		}
	}

	for _, m := range regexp.MustCompile(`el\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(string(script), -1) {
		if !strings.Contains(string(page), `id="`+m[1]+`"`) {
			t.Errorf("system.js draws into #%s, which is not on the page", m[1])
		}
	}

	for _, want := range []string{
		`<script src="/js/system.js"></script>`,
		`<section class="view view-system" data-view="system" hidden>`,
		`<button type="button" class="nav-item" data-view="system">`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %s", want)
		}
	}

	// The activity, the machine's load and what it knows are still here,
	// under Details. The older settings cards moved to the Settings screen
	// in step 9 (prefs_page_test.go holds them there).
	start := strings.Index(string(page), `id="sys-more"`)
	end := strings.Index(string(page), `<aside class="sys-side"`)

	if start < 0 || end < start {
		t.Fatal("no Details on the System screen")
	}

	for _, id := range []string{`data-area="activity"`, `data-area="monitor"`, `data-area="commands"`} {
		if !strings.Contains(string(page)[start:end], id) {
			t.Errorf("%s is no longer under Details", id)
		}
	}

	for _, id := range []string{`id="settings-form"`, `id="provider-rows"`, `id="engine-meta"`} {
		if strings.Count(string(page), id) != 1 || strings.Contains(string(page)[start:end], id) {
			t.Errorf("%s is on the page %d times, or still on the System screen", id, strings.Count(string(page), id))
		}
	}
}

func TestTheSystemScreenDrawsAndAnswersEachPress(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, _ := assets.ReadFile("assets/js/system.js")
	os.WriteFile(filepath.Join(dir, "system.js"), src, 0o644)

	page, _ := assets.ReadFile("assets/index.html")
	start := strings.Index(string(page), `<section class="view view-system"`)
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
const code = fs.readFileSync(path.join(process.argv[2], 'system.js'), 'utf8');
const byId = {};
const sys = h('div', { class: 'sys' });
const section = h('section', { class: 'view', 'data-view': 'system' }, sys);
for (const id of `+string(idsJSON)+`) { const e = h(/^sys-(groups|conns|models|models-details|prof-list|claude-list)$/.test(id) ? 'ul' : 'div', { id }); byId[id] = e; sys.appendChild(e); }
byId['sys-more'].hidden = true;
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.replaceChildren = function (...kids) { this.children = []; this.text = ''; for (const k of kids) this.appendChild(k); };
El.prototype.click = function () { if (!this.disabled) fire(this, 'click', { target: this }); };
const navCode = h('button', { class: 'nav-item', 'data-view': 'code' });
const body = h('body', {}, section, navCode);
const document = { body, documentElement: h('html'), readyState: 'complete', getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
let here = true;
let reminders = false;
const system = () => ({
    groups: [
        { id: 'books', on: true, tools: ['record_invoice', 'import_invoices', 'vat_summary'], from: ['smallbiz'],
          givers: [{ key: 'smallbiz', en: 'Small business', bg: 'Малък бизнес' }, { key: 'accounting', en: 'Accounting', bg: 'Счетоводство и данъци' }] },
        { id: 'pictures', on: true, by_hand: 'on', tools: ['make_a_picture', 'make_a_video'], givers: [{ key: 'photo', en: 'Photos', bg: 'Снимки и дизайн' }] },
        { id: 'admin', on: false, tools: ['run_as_admin'], givers: [] } ],
    profiles: { shown: [{ key: 'office', en: 'Office', bg: 'Офис и документи', chosen: true }, { key: 'smallbiz', en: 'Small business', bg: 'Малък бизнес', chosen: true },
        { key: 'dev', en: 'Developer', bg: 'Програмист' }], all: false, count: 30 },
    connections: [
        { id: 'files', title: 'Файлове', state: 'works', client: 'Claude Desktop', calls: 48 },
        { id: 'calendar', title: 'Календар', state: 'waits', client: 'Claude Code', changed: true, transport: 'stdio',
          command: ['npx', '-y', '@example/calendar'], settings: ['NODE_OPTIONS=--require x.js'], secrets: ['CAL_TOKEN'], shown: 'f1', calls: 0 },
        { id: 'github', title: 'GitHub', state: 'signin', remote: true, calls: 0 },
        { title: 'Postgres', state: 'found', client: 'Cursor', key: 'k1', print: 'p1', remote: true },
        { id: 'notes', title: 'Бележки', state: 'waits', client: 'Claude Code', changed: true, transport: 'stdio', command: ['notes'],
          agents: ['assistant', 'researcher'], shown: 'f2', calls: 0 } ],
    models: [ { task: 'talk', where: 'here', speed: 'quick', model: 'qwen3:4b', auto: true, careful: 'qwen3:14b' },
        { task: 'documents', where: 'here', speed: 'quick', model: 'nomic' }, { task: 'code', where: 'key', service: 'Anthropic', model: 'claude' },
        { task: 'pictures', where: 'off' } ],
});
const outside = () => ({ subjects: [ { id: 'programs', allowed: true }, { id: 'memory', allowed: true }, { id: 'reminders', allowed: reminders }, { id: 'ask', allowed: false } ] });
const posted = [];
const reply = (status, body) => ({ ok: status < 400, status, json: async () => body });
const fetch = async (url, init) => {
    if (init && init.method === 'POST') {
        posted.push(url + ' ' + (init.body || ''));
        if (url === '/api/outside/allow') { reminders = JSON.parse(init.body).allowed; return reply(200, outside()); }
        if (url === '/api/outside/connect') return reply(200, { done: { file: '/home/you/.claude.json', backup: '' } });
        return reply(200, {});
    }
    if (url === '/api/system') { const v = system(); if (!here) v.connections.push({ id: 'node', title: 'Node', state: 'missing', calls: 0 }); return reply(200, v); }
    if (url === '/api/upkeep/use') return reply(200, { used: [ { name: 'make_a_picture', times: 14, state: 'on' }, { name: 'vat_summary', times: 1, state: 'on' } ] });
    if (url === '/api/outside') return reply(here ? 200 : 403, outside());
    if (url === '/api/outside/connect') return reply(here ? 200 : 403, { programs: [ { client: 'claude-code', title: 'Claude Code', file: '/home/you/.claude.json',
        entry: '"pn-scripts-assistant": {}', seen: 's1', state: 'absent' } ] });
    return reply(404, {});
};
const bgWords = JSON.parse(fs.readFileSync(path.join(process.argv[2], 'words.json'), 'utf8'));
const winListeners = {};
const window = { pnT: (k, v) => { let s = bgWords[k] || k; for (const [a, b] of Object.entries(v || {})) s = s.split('{' + a + '}').join(b); return s; }, pnLang: () => 'bg',
    pnDesk: { here: () => here, read: (u, i) => i, refused: () => false },
    addEventListener(type, fn) { (winListeners[type] = winListeners[type] || []).push(fn); },
    dispatchEvent(ev) { for (const fn of winListeners[ev.type] || []) fn(ev); } };
global.CustomEvent = class { constructor(type, init) { this.type = type; this.detail = init && init.detail; } };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 12; i++) await tick(); };
const rows = (id) => byId[id].querySelectorAll('li').filter((l) => l.parentNode === byId[id]);
(async () => {
    new Function('window', 'document', 'fetch', 'localStorage', code)(window, document, fetch, localStorage);
    await settle();
    const out = {};
    out.label = byId['sys-groups-label'].textContent;
    out.groups = rows('sys-groups').map((r) => r.textContent);
    out.groupSwitches = rows('sys-groups').map((r) => r.querySelector('.sys-switch').getAttribute('aria-label'));
    out.conns = rows('sys-conns').map((r) => r.textContent);
    out.models = rows('sys-models').map((r) => r.textContent);
    out.what = byId['sys-claude-what'].textContent;
    out.claudeShown = !byId['sys-claude'].hidden;

    // A group switched on posts its id; the works switch stops it.
    rows('sys-groups')[2].querySelector('.sys-switch').click();
    await settle();
    rows('sys-conns')[0].querySelector('.sys-switch').click();
    await settle();

    // Approve: the first press shows what runs and sends nothing.
    rows('sys-conns')[1].querySelector('button').click();
    await settle();
    out.approveShows = rows('sys-conns')[1].textContent;
    out.postedBeforeYes = posted.filter((p) => p.includes('/approve')).length;
    rows('sys-conns')[1].querySelector('.sys-approve .day-btn-fill').click();
    await settle();
    // One granted to more than the assistant keeps them on the new yes.
    rows('sys-conns')[4].querySelector('button').click();
    await settle();
    rows('sys-conns')[4].querySelector('.sys-approve .day-btn-fill').click();
    await settle();

    // Bring in carries the entry's key and fingerprint; Sign in begins one.
    rows('sys-conns')[3].querySelector('button').click();
    await settle();
    rows('sys-conns')[2].querySelector('button').click();
    await settle();

    // Reminders allowed: the sentence no longer says they change nothing.
    rows('sys-claude-list')[2].querySelector('.sys-switch').click();
    await settle();
    out.whatAfter = byId['sys-claude-what'].textContent;

    // Connecting shows the file and the line before writing.
    byId['sys-claude-connect'].click();
    await settle();
    out.plan = byId['sys-claude-plan'].textContent;
    out.postedBeforeWrite = posted.filter((p) => p.startsWith('/api/outside/connect')).length;
    byId['sys-claude-plan'].querySelector('.day-btn-fill').click();
    await settle();
    out.connectSaid = byId['sys-claude-said'].textContent;

    // The model for pictures leads to its switch; Details names the models.
    byId['sys-models-toggle'].click();
    out.details = byId['sys-models-details'].textContent;
    out.detailsShown = !byId['sys-models-details'].hidden;
    out.posted = posted.slice();

    // Not the window: shown, never switched.
    here = false;
    await window.pnSystem.load();
    await window.pnSystem.loadClaude();
    await settle();
    out.awayShown = !byId['sys-away'].hidden;
    out.awaySwitches = byId['sys-groups'].querySelectorAll('.sys-switch').length + byId['sys-conns'].querySelectorAll('button').length;
    out.awayConns = byId['sys-conns'].querySelectorAll('li').filter((l) => l.parentNode === byId['sys-conns']).map((l) => l.textContent);
    out.awayPills = byId['sys-groups'].querySelectorAll('.sys-pill').map((p) => p.textContent);
    out.awayProfiles = byId['sys-prof-list'].querySelectorAll('li').map((l) => l.textContent + (l.cls().includes('is-on') ? '*' : ''));
    out.awayClaude = !byId['sys-claude'].hidden;
    out.awayModels = byId['sys-models'].querySelectorAll('button').length;
    out.sysAway = sys.cls().includes('is-away');
    console.log(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`), 0o644)

	// The page's Bulgarian, as pnT would give it.
	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	words := map[string]string{}

	for _, m := range regexp.MustCompile(`'((?:sys2|org|con|extras|prof|desk|out|day)\.[A-Za-z0-9.]+)': \[\s*'(?:[^'\\]|\\.)*',\s*'([^']*)'`).FindAllStringSubmatch(string(i18n), -1) {
		words[m[1]] = m[2]
	}

	raw, _ := json.Marshal(words)
	os.WriteFile(filepath.Join(dir, "words.json"), raw, 0o644)

	run, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, run)
	}

	var out struct {
		Label, What, WhatAfter, ApproveShows, Plan, ConnectSaid, Details string
		Groups, GroupSwitches, Conns, Models, Posted, AwayPills          []string
		AwayProfiles, AwayConns                                          []string
		ClaudeShown, DetailsShown, AwayShown, AwayClaude, SysAway        bool
		PostedBeforeYes, PostedBeforeWrite, AwaySwitches, AwayModels     int
	}

	if err := json.Unmarshal(run, &out); err != nil {
		t.Fatalf("%v\n%s", err, run)
	}

	expect := func(what string, ok bool, got any) {
		t.Helper()

		if !ok {
			t.Errorf("%s: %v", what, got)
		}
	}

	expect("the count", out.Label == "Допълнителни умения · 2 от 3 включени", out.Label)
	expect("a group on by a profile", len(out.Groups) == 3 && strings.Contains(out.Groups[0], "3 инструмента · профили „Малък бизнес“, „Счетоводство и данъци“ · ползвано 1 път") &&
		strings.Contains(out.Groups[0], "включено от профил „Малък бизнес“"), out.Groups)
	expect("a group on by hand, used", len(out.Groups) == 3 && strings.Contains(out.Groups[1], "ползвано 14 пъти") && strings.Contains(out.Groups[1], "включено от вас"), out.Groups)
	expect("admin in words", len(out.Groups) == 3 && strings.Contains(out.Groups[2], "системата пита всеки път") && !strings.Contains(out.Groups[2], "инструмент"), out.Groups)
	expect("switch labels", len(out.GroupSwitches) == 3 && out.GroupSwitches[2] == "Включи Права на администратор" && strings.HasPrefix(out.GroupSwitches[0], "Изключи"), out.GroupSwitches)
	expect("connections in one state each", len(out.Conns) == 5 &&
		strings.Contains(out.Conns[0], "● работи") && strings.Contains(out.Conns[0], "внесена от Claude Desktop · ползвано 48 пъти") &&
		strings.Contains(out.Conns[1], "● чака вас") && strings.Contains(out.Conns[1], "променена в Claude Code · пита ви отново") &&
		strings.Contains(out.Conns[2], "● без вход") && strings.Contains(out.Conns[2], "сървър извън компютъра · иска вход") &&
		strings.Contains(out.Conns[3], "● намерена") && strings.Contains(out.Conns[3], "намерена в Cursor · не е внесена"), out.Conns)
	expect("models in words", len(out.Models) == 4 && strings.Contains(out.Models[0], "Бърз · на компютъра") &&
		strings.Contains(out.Models[2], "Anthropic · ваш ключ") && strings.Contains(out.Models[3], "изключено"), out.Models)
	expect("nothing changes while nothing is handed over", strings.HasSuffix(out.What, "Нищо не променят."), out.What)
	expect("reminders said once allowed", strings.Contains(out.WhatAfter, "Могат също да оставят напомняния.") && !strings.Contains(out.WhatAfter, "Нищо не променят"), out.WhatAfter)
	expect("approve shows what runs first", out.PostedBeforeYes == 0 && strings.Contains(out.ApproveShows, "npx -y @example/calendar") &&
		strings.Contains(out.ApproveShows, "CAL_TOKEN") && strings.Contains(out.ApproveShows, "NODE_OPTIONS=--require x.js"), []any{out.PostedBeforeYes, out.ApproveShows})
	expect("the plan shown before it is written", out.PostedBeforeWrite == 0 && strings.Contains(out.Plan, "/home/you/.claude.json") &&
		strings.Contains(out.Plan, "pn-scripts-assistant"), out.Plan)
	expect("written", strings.Contains(out.ConnectSaid, ".claude.json"), out.ConnectSaid)
	expect("details name the models", out.DetailsShown && strings.Contains(out.Details, "qwen3:4b") && strings.Contains(out.Details, "qwen3:14b"), out.Details)

	wantPosts := []string{
		`/api/extras {"id":"admin","on":true}`,
		`/api/integrations/files/deactivate {}`,
		`/api/integrations/calendar/approve {"agents":["assistant"],"shown":"f1"}`,
		`/api/integrations/notes/approve {"agents":["assistant","researcher"],"shown":"f2"}`,
		`/api/integrations/import {"key":"k1","print":"p1"}`,
		`/api/signin/github/begin`,
		`/api/outside/allow {"subject":"reminders","allowed":true}`,
		`/api/outside/connect {"client":"claude-code","seen":"s1"}`,
	}

	for _, w := range wantPosts {
		found := false
		for _, p := range out.Posted {
			found = found || strings.TrimSpace(p) == w
		}

		expect("posted "+w, found, out.Posted)
	}

	expect("posted nothing else", len(out.Posted) == len(wantPosts), out.Posted)
	expect("not the window: the note", out.AwayShown && out.SysAway, out.AwayShown)
	expect("not the window: a missing part said without its name", len(out.AwayConns) == 6 && strings.HasSuffix(out.AwayConns[5], "трябва да се инсталира част на компютъра"), out.AwayConns)
	expect("not the window: nothing to press", out.AwaySwitches == 0 && out.AwayModels == 0 && !out.AwayClaude, []any{out.AwaySwitches, out.AwayModels, out.AwayClaude})
	expect("not the window: what is on", len(out.AwayPills) == 3 && out.AwayPills[0] == "● включено" && out.AwayPills[2] == "○ изключено", out.AwayPills)
	expect("not the window: the profiles chosen", len(out.AwayProfiles) == 4 && out.AwayProfiles[0] == "Офис и документи*" && out.AwayProfiles[2] == "Програмист", out.AwayProfiles)
}
