package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * Interface 2.0, step 1 (06.12.2026): the theme kept per device, and the
 * phone's menu screen. Both run the page's own scripts in node, on a small
 * stand-in for the document that knows the few selectors they use.
 */

// fakeDOM is a document of plain objects: elements with ids, classes,
// attributes and children, focus, inert, events, and a selector matcher for
// tag, #id, .class, [attr] and [attr="value"], joined by spaces or ">", in
// comma lists.
const fakeDOM = `
const listeners = new Map();
function on(target, type, fn) { const k = target; if (!listeners.has(k)) listeners.set(k, []); listeners.get(k).push({ type, fn }); }
function fire(target, type, init) {
    const ev = Object.assign({ type, target, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() { this.stopped = true; } }, init || {});
    for (const l of (listeners.get(target) || [])) if (l.type === type) l.fn(ev);
    return ev;
}
let focused = null;
class El {
    constructor(tag, attrs, kids) {
        this.tagName = tag.toUpperCase();
        this.attrs = {};
        this.children = [];
        this.parentNode = null;
        this.inert = false;
        this.text = '';
        for (const [k, v] of Object.entries(attrs || {})) this.setAttribute(k, v);
        for (const k of kids || []) this.appendChild(k);
        const self = this;
        this.classList = {
            add(c) { const s = new Set(self.cls()); s.add(c); self.attrs.class = [...s].join(' '); },
            remove(c) { self.attrs.class = self.cls().filter((x) => x !== c).join(' '); },
            contains(c) { return self.cls().includes(c); },
            toggle(c, on) { const want = on === undefined ? !this.contains(c) : on; want ? this.add(c) : this.remove(c); return want; },
        };
        this.dataset = new Proxy({}, {
            get: (_, k) => self.attrs['data-' + k.replace(/[A-Z]/g, (m) => '-' + m.toLowerCase())],
            set: (_, k, v) => { self.attrs['data-' + k.replace(/[A-Z]/g, (m) => '-' + m.toLowerCase())] = String(v); return true; },
        });
    }
    cls() { return (this.attrs.class || '').split(/\s+/).filter(Boolean); }
    get id() { return this.attrs.id || ''; }
    get hidden() { return 'hidden' in this.attrs; }
    set hidden(v) { if (v) this.attrs.hidden = ''; else delete this.attrs.hidden; }
    setAttribute(k, v) { this.attrs[k] = String(v); }
    getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
    hasAttribute(k) { return k in this.attrs; }
    removeAttribute(k) { delete this.attrs[k]; }
    appendChild(c) { c.parentNode = this; this.children.push(c); return c; }
    append(...kids) { for (const c of kids) this.appendChild(c); }
    get textContent() { return this.text + this.children.map((c) => c.textContent).join(''); }
    set textContent(v) { this.children = []; this.text = String(v); }
    addEventListener(type, fn) { on(this, type, fn); }
    focus() { focused = this; }
    closest(sel) { let e = this; while (e) { if (e.matches && e.matches(sel)) return e; e = e.parentNode; } return null; }
    all() { const out = []; const walk = (e) => { for (const c of e.children) { out.push(c); walk(c); } }; walk(this); return out; }
    matches(sel) { return sel.split(',').some((one) => matchChain(this, one.trim())); }
    querySelectorAll(sel) { return this.all().filter((e) => e.matches(sel)); }
    querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
}
function simple(e, part) {
    const re = /([a-z]+)|#([\w-]+)|\.([\w-]+)|\[([\w-]+)(?:="([^"]*)")?\]|:not\(\[([\w-]+)\]\)/gi;
    let m; let rest = part;
    while ((m = re.exec(part))) {
        rest = rest.replace(m[0], '');
        if (m[1] && e.tagName !== m[1].toUpperCase()) return false;
        if (m[2] && e.id !== m[2]) return false;
        if (m[3] && !e.cls().includes(m[3])) return false;
        if (m[4] && (!(m[4] in e.attrs) || (m[5] !== undefined && e.attrs[m[4]] !== m[5]))) return false;
        if (m[6] && (m[6] in e.attrs)) return false;
    }
    if (rest.trim()) throw new Error('fake DOM cannot match ' + part);
    return true;
}
function matchChain(e, sel) {
    const parts = sel.replace(/\s*>\s*/g, ' > ').split(/\s+/);
    function back(el, i) {
        if (!simple(el, parts[i])) return false;
        if (i === 0) return true;
        if (parts[i - 1] === '>') return el.parentNode && el.parentNode.matches && back(el.parentNode, i - 2);
        for (let a = el.parentNode; a && a.matches; a = a.parentNode) if (back(a, i - 1)) return true;
        return false;
    }
    return back(e, parts.length - 1);
}
const h = (tag, attrs, ...kids) => new El(tag, attrs, kids);
const store = new Map();
let storageFails = false;
const localStorage = {
    getItem(k) { if (storageFails) throw new Error('refused'); return store.has(k) ? store.get(k) : null; },
    setItem(k, v) { if (storageFails) throw new Error('refused'); store.set(k, String(v)); },
};
let systemDark = false;
const mq = new Map();
function matchMedia(q) {
    if (!mq.has(q)) {
        const m = { media: q, fns: [], addEventListener(t, f) { this.fns.push(f); } };
        Object.defineProperty(m, 'matches', { get: () => (q.includes('prefers-color-scheme: dark') ? systemDark : q.includes('max-width: 760px') ? true : false) });
        mq.set(q, m);
    }
    return mq.get(q);
}
`

func runPageScript(t *testing.T, script string) map[string]json.RawMessage {
	t.Helper()

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	for _, name := range []string{"theme.js", "shell.js"} {
		src, err := assets.ReadFile("assets/js/" + name)
		if err != nil {
			t.Fatal(err)
		}

		os.WriteFile(filepath.Join(dir, name), src, 0o644)
	}

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+script), 0o644)

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}

	var got map[string]json.RawMessage
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	return got
}

// The theme a person chooses is kept on that device and comes back with the
// next page; "As the system" follows the system, also when it changes; a
// device that refuses storage still gets the colours it asked for.
func TestTheThemeChosenIsKeptOnThisDevice(t *testing.T) {
	got := runPageScript(t, `
const fs = require('fs');
const path = require('path');
const dir = process.argv[2];
const code = fs.readFileSync(path.join(dir, 'theme.js'), 'utf8');

function page() {
    const html = h('html');
    const buttons = ['light', 'dark', 'system'].map((c) => h('button', { 'data-theme-choice': c }));
    const body = h('body', {}, ...buttons);
    html.appendChild(body);
    const document = {
        documentElement: html, readyState: 'complete',
        querySelectorAll: (s) => html.querySelectorAll(s),
        addEventListener: (type, fn) => on(document, type, fn),
    };
    const window = { localStorage, matchMedia, dispatchEvent(e) { if (e.type === 'pn-theme') told.push(e.detail.theme); } };
    window.CustomEvent = class { constructor(type, init) { this.type = type; this.detail = init && init.detail; } };
    new Function('window', 'document', 'CustomEvent', code)(window, document, window.CustomEvent);
    const pressed = () => buttons.filter((b) => b.getAttribute('aria-pressed') === 'true').map((b) => b.dataset.themeChoice);
    return { html, buttons, window, document, pressed };
}

const out = {};
const told = [];

// A first start, the system light: "As the system", light.
let p = page();
out.first = [p.window.pnTheme.get(), p.html.dataset.theme, p.pressed()];

// The system turns dark while the page is open.
systemDark = true;
for (const f of matchMedia('(prefers-color-scheme: dark)').fns) f();
out.followed = p.html.dataset.theme;
// And the page is told, so colours drawn by script follow it too.
out.toldOfIt = told.slice();

// Light chosen with its button; kept.
fire(p.document, 'click', { target: p.buttons[0] });
out.chosen = [p.window.pnTheme.get(), p.html.dataset.theme, p.pressed(), store.get('pn-theme')];

// The next page on this device: still light, though the system is dark.
p = page();
out.reopened = [p.window.pnTheme.get(), p.html.dataset.theme, p.pressed()];

// Something else in storage is not a theme.
store.set('pn-theme', 'purple');
p = page();
out.nonsense = [p.window.pnTheme.get(), p.html.dataset.theme];
out.refusedWord = p.window.pnTheme.set('purple');

// Storage refused (a private window): the choice still applies.
storageFails = true;
p = page();
out.noStorage = [p.window.pnTheme.get(), p.html.dataset.theme];
p.window.pnTheme.set('dark');
out.noStorageSet = p.html.dataset.theme;

process.stdout.write(JSON.stringify(out));
`)

	expect := map[string]string{
		"first":        `["system","light",["system"]]`,
		"followed":     `"dark"`,
		"toldOfIt":     `["dark"]`,
		"chosen":       `["light","light",["light"],"light"]`,
		"reopened":     `["light","light",["light"]]`,
		"nonsense":     `["system","dark"]`,
		"refusedWord":  `false`,
		"noStorage":    `["system","dark"]`,
		"noStorageSet": `"dark"`,
	}

	for key, want := range expect {
		if string(got[key]) != want {
			t.Errorf("%s: %s, want %s", key, got[key], want)
		}
	}
}

// The phone's menu: the ≡ button opens the column as a screen of its own,
// says so (aria-expanded, a dialog), makes the page behind it inert and puts
// the focus on its close button; Escape and the close button put everything
// back and the focus on ≡; choosing a place closes it and marks the tab.
func TestThePhoneMenuOpensAsAScreenAndGivesTheFocusBack(t *testing.T) {
	got := runPageScript(t, `
const fs = require('fs');
const path = require('path');
const dir = process.argv[2];
const code = fs.readFileSync(path.join(dir, 'shell.js'), 'utf8');

const ids = {};
const x = (tag, attrs, ...kids) => { const e = h(tag, attrs, ...kids); if (attrs && attrs.id) ids[attrs.id] = e; return e; };
const menuOpen = x('button', { id: 'menu-open', 'aria-expanded': 'false' });
const menuClose = x('button', { id: 'menu-close' });
const title = x('h1', { id: 'view-title', 'data-i18n': 'nav2.console' });
const topbar = x('header', { class: 'topbar' }, menuOpen, x('div', { class: 'head-title' }, title));
const item = (view, key) => x('button', { class: 'nav-item', 'data-view': view }, x('span', { 'data-i18n': key }));
const more = x('div', { class: 'nav-more', id: 'nav-more', hidden: '' }, item('deeds', 'nav.deeds'));
const nav = x('nav', { class: 'nav', id: 'nav' }, x('div', { class: 'menu-head' }, menuClose),
    x('button', { class: 'nav-new', 'data-command': 'new' }),
    x('div', { class: 'nav-primary' }, item('console', 'nav2.console'), item('tasks', 'nav2.day')),
    x('button', { id: 'nav-more-toggle', 'aria-expanded': 'false' }), more);
const main = x('main', { class: 'main' });
const talkbar = x('footer', { class: 'talkbar' }, x('textarea', { id: 'input' }));
const tabs = x('nav', { class: 'tabbar' }, x('button', { class: 'tab-item', 'data-view': 'console' }), x('button', { class: 'tab-item', 'data-view': 'tasks' }));
const aside = x('aside', { class: 'conv-aside' });
const shell = x('div', { class: 'shell' }, topbar, nav, main, talkbar, tabs, aside);
const body = h('body', {}, shell);

const document = {
    body,
    getElementById: (id) => ids[id] || null,
    querySelector: (s) => body.querySelector(s),
    querySelectorAll: (s) => body.querySelectorAll(s),
    addEventListener: (type, fn) => on(document, type, fn),
    get activeElement() { return focused; },
};
const words = { 'nav2.console': 'Conversation', 'nav2.day': 'Day and tasks', 'nav.deeds': 'What I did' };
const window = { matchMedia, localStorage, addEventListener() {}, dispatchEvent() {}, pnT: (k) => words[k] || k, pnLang: () => 'en' };
new Function('window', 'document', 'MutationObserver', code)(window, document, undefined);

const state = () => ({
    open: shell.classList.contains('menu-open'),
    expanded: menuOpen.getAttribute('aria-expanded'),
    dialog: nav.getAttribute('role'),
    modal: nav.getAttribute('aria-modal'),
    inert: [topbar, main, talkbar, tabs, aside].map((e) => e.inert),
    focus: focused && focused.id,
});

const out = {};
fire(menuOpen, 'click');
out.opened = state();
const esc = fire(document, 'keydown', { key: 'Escape' });
out.escaped = state();
out.escapeStopped = Boolean(esc.stopped);
fire(menuOpen, 'click');
fire(menuClose, 'click');
out.closed = state();

// Choosing a place (dashboard.js calls shown) closes the menu, titles the
// screen and marks the phone's tab.
fire(menuOpen, 'click');
window.pnShell.shown('tasks', 'tasks');
out.chosen = { open: shell.classList.contains('menu-open'), title: title.textContent,
    tab: tabs.querySelector('.tab-item[aria-current="page"]').dataset.view,
    inert: main.inert, focus: focused && focused.id };

// A place inside "More sections" opens that list so it is seen.
window.pnShell.shown('deeds', 'deeds');
out.more = { hidden: more.hidden, expanded: ids['nav-more-toggle'].getAttribute('aria-expanded') };

process.stdout.write(JSON.stringify(out));
`)

	expect := map[string]string{
		"opened":        `{"open":true,"expanded":"true","dialog":"dialog","modal":"true","inert":[true,true,true,true,true],"focus":"menu-close"}`,
		"escaped":       `{"open":false,"expanded":"false","dialog":null,"modal":null,"inert":[false,false,false,false,false],"focus":"menu-open"}`,
		"escapeStopped": `true`,
		"closed":        `{"open":false,"expanded":"false","dialog":null,"modal":null,"inert":[false,false,false,false,false],"focus":"menu-open"}`,
		// The place chosen has the focus, not an entry of the closed menu.
		"chosen": `{"open":false,"title":"Day and tasks","tab":"tasks","inert":false,"focus":"view-title"}`,
		"more":   `{"hidden":false,"expanded":"true"}`,
	}

	for key, want := range expect {
		if string(got[key]) != want {
			t.Errorf("%s: %s, want %s", key, got[key], want)
		}
	}
}

// The markup the two scripts need: theme.js in the head before the body is
// drawn, the three theme buttons as real buttons saying whether they are
// pressed, the menu button controlling the column, and the four tabs.
func TestTheShellMarkupCarriesTheThemeAndThePhoneMenu(t *testing.T) {
	raw, err := assets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}

	page := string(raw)
	head := page[:strings.Index(page, "<body>")]

	if !strings.Contains(head, `<script src="/js/theme.js"></script>`) {
		t.Error("theme.js is not in the head, so the first frame has no theme")
	}

	for _, choice := range []string{"light", "dark", "system"} {
		if !strings.Contains(page, `<button type="button" data-theme-choice="`+choice+`" aria-pressed="false"`) {
			t.Errorf("no theme button for %s", choice)
		}
	}

	for _, want := range []string{
		`id="menu-open" aria-expanded="false" aria-controls="nav"`,
		`<nav class="nav" id="nav"`,
		`id="menu-close"`,
		`class="tab-item" data-view="console"`,
		`class="tab-item" data-view="tasks"`,
		`class="tab-item" data-view="documents"`,
		`class="tab-item" data-view="memory"`,
		`<script src="/js/shell.js"></script>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

// Attaching by path: a bare name is refused, a path copied with quotes (as
// Windows' "Copy as path" gives it) is taken without them, and the files go
// with the message only once it is sent: a message refused while the
// assistant is busy keeps them (review, 06.12.2026).
func TestAttachedFilesGoWithTheMessageThatIsSent(t *testing.T) {
	got := runPageScript(t, `
const fs = require('fs');
const path = require('path');
const dir = process.argv[2];
const code = fs.readFileSync(path.join(dir, 'shell.js'), 'utf8');
const ids = {};
const x = (tag, attrs, ...kids) => { const e = h(tag, attrs, ...kids); if (attrs && attrs.id) ids[attrs.id] = e; return e; };
const row = x('div', { id: 'attach-row', hidden: '' }, x('input', { id: 'attach-path' }), x('button', { id: 'attach-add' }), x('p', { id: 'attach-said', hidden: '' }));
const shell = x('div', { class: 'shell' }, x('button', { id: 'attach' }), row, x('div', { id: 'attached', hidden: '' }), x('textarea', { id: 'input' }));
const body = h('body', {}, shell);
const document = { body, getElementById: (id) => ids[id] || null, querySelector: (s) => body.querySelector(s),
    querySelectorAll: (s) => body.querySelectorAll(s), addEventListener: (type, fn) => on(document, type, fn), get activeElement() { return focused; } };
document.createElement = (tag) => h(tag);
const window = { matchMedia, localStorage, addEventListener() {}, dispatchEvent() {}, pnT: (k, v) => (k === 'att.line' ? 'Attached file: ' + v.path : k), pnLang: () => 'en' };
new Function('window', 'document', 'MutationObserver', code)(window, document, undefined);
const box = ids['attach-path'];
const add = (text) => { box.value = text; fire(ids['attach-add'], 'click'); };
const out = {};
add('offer.pdf');
out.bare = { said: !ids['attach-said'].hidden, count: ids['attached'].children.length };
add('"C:\\Users\\you\\offer.pdf"');
add('/home/you/notes.txt');
out.lines = window.pnShell.attachedLines('Look at these');
// Refused while busy: nothing was sent, the files stay.
out.stayed = ids['attached'].children.length;
window.pnShell.sent();
out.afterSent = { count: ids['attached'].children.length, lines: window.pnShell.attachedLines('Next') };
process.stdout.write(JSON.stringify(out));
`)

	expect := map[string]string{
		"bare":      `{"said":true,"count":0}`,
		"lines":     `"Attached file: C:\\Users\\you\\offer.pdf\nAttached file: /home/you/notes.txt\nLook at these"`,
		"stayed":    `2`,
		"afterSent": `{"count":0,"lines":"Next"}`,
	}

	for key, want := range expect {
		if string(got[key]) != want {
			t.Errorf("%s: %s, want %s", key, got[key], want)
		}
	}
}

// The banners that must be read whatever the theme (the recovery key, shown
// once, and the drive gone) keep dark words on their own bright ground in
// both themes: the light theme's white "on warning" would leave them at
// about 1.6:1 (review, 06.12.2026).
func TestTheBannersStayReadableInTheLightTheme(t *testing.T) {
	css := readAsset(t, filepath.Join("css", "console.css"))

	for _, rule := range []string{".recovery a {", ".recovery button {"} {
		at := strings.Index(css, rule)
		if at < 0 {
			t.Fatalf("no %s rule", rule)
		}

		body := css[at : at+strings.Index(css[at:], "}")]
		if strings.Contains(body, "var(--on-warn)") {
			t.Errorf("%s takes the theme's words-on-warning colour, white in the light theme: %s", rule, body)
		}
	}

	for _, at := range []int{strings.Index(css, ".drive-lost {")} {
		body := css[at : at+strings.Index(css[at:], "}")]
		if strings.Contains(body, "var(--on-warn)") {
			t.Errorf(".drive-lost takes the theme's words-on-warning colour, white in the light theme")
		}
	}
}

// A conversation opened from the column is shown: the Conversation view in
// front and the phone's menu closed (review, 06.12.2026: it loaded into a
// hidden view).
func TestOpeningAConversationShowsIt(t *testing.T) {
	src := readAsset(t, filepath.Join("js", "console.js"))
	at := strings.Index(src, "window.brainOpenConversation = async function (id) {")

	if at < 0 {
		t.Fatal("no brainOpenConversation")
	}

	body := src[at : at+400]
	if !strings.Contains(body, "window.pnShow('console')") {
		t.Errorf("opening a conversation does not bring the Conversation view to the front:\n%s", body)
	}
}

// Documents opens its own screen (interface 2.0, step 2), marked as
// Documents, without pressing System (step 1 borrowed System's page; a walk
// on 06.12.2026 found that going round in circles).
func TestDocumentsOpensItsOwnScreen(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, err := assets.ReadFile("assets/js/dashboard.js")
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(dir, "dashboard.js"), src, 0o644)
	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const code = fs.readFileSync(path.join(process.argv[2], 'dashboard.js'), 'utf8');
const ids = {};
const x = (tag, attrs, ...kids) => { const e = h(tag, attrs, ...kids); if (attrs && attrs.id) ids[attrs.id] = e; return e; };
const item = (view) => x('button', { class: 'nav-item', 'data-view': view });
const system = item('system');
const documents = item('documents');
const card = x('div', { class: 'card' }, x('div', { id: 'places' }));
card.scrollIntoView = () => { scrolled++; };
let scrolled = 0;
const body = h('body', {}, x('nav', { class: 'nav' }, item('console'), documents, system),
    x('section', { class: 'view', 'data-view': 'console' }, x('div', { class: 'dash' })),
    x('section', { class: 'view', 'data-view': 'system', hidden: '' }, card),
    x('section', { class: 'view', 'data-view': 'documents', hidden: '' }));
El.prototype.click = function () { fire(this, 'click'); };
const document = { body, documentElement: h('html'), getElementById: (id) => ids[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s),
    addEventListener: (type, fn) => on(document, type, fn), readyState: 'complete' };
let systemLoads = 0;
system.addEventListener('click', () => { systemLoads++; });
const shown = [];
const window = { pnT: (k) => k, pnLang: () => 'en', addEventListener() {}, dispatchEvent() {},
    pnShell: { shown: (name, view) => shown.push(name + ':' + view) }, brainMapState() {} };
const noop = () => 0;
const frames = [];
try {
    new Function('window', 'document', 'setInterval', 'setTimeout', 'requestAnimationFrame', 'fetch', 'CustomEvent', code)(
        window, document, noop, noop, (f) => { frames.push(f); return 1; }, () => Promise.reject(new Error('no server')), class { constructor(t, i) { this.detail = i && i.detail; } });
} catch (err) {
    process.stdout.write(JSON.stringify({ started: String(err), at: String(err.stack).split('\n').slice(0, 6).join(' / ') }));
    process.exit(0);
}
let error = '';
try { frames.length = 0; documents.click(); for (const f of frames.splice(0)) { try { f(0); } catch {} } } catch (err) { error = String(err).slice(0, 80); }
process.stdout.write(JSON.stringify({
    error, systemLoads, scrolled,
    systemShown: !document.querySelector('section.view[data-view="system"]').hidden,
    documentsShown: !document.querySelector('section.view[data-view="documents"]').hidden,
    active: body.querySelectorAll('.nav-item').filter((b) => b.classList.contains('is-active')).map((b) => b.dataset.view),
    last: shown[shown.length - 1],
}));
`), 0o644)

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}

	want := `{"error":"","systemLoads":0,"scrolled":0,"systemShown":false,"documentsShown":true,"active":["documents"],"last":"documents:documents"}`
	if strings.TrimSpace(string(out)) != want {
		t.Errorf("pressing Documents: %s\nwant %s", out, want)
	}
}
