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
 * The Settings screen (interface 2.0, step 9; prefs.js). Its words exist in
 * both languages and every element it draws into is on the page; in node,
 * on the small stand-in document of shell_page_test.go: the model cards in
 * plain words with the one thing to press on each; privacy as two switches
 * and how much it asks, a company's model asked about once more before
 * anything is posted; the voice; the paired devices, taken away on the
 * second press only; the window's refusal said in the page's language; and
 * a page that is not the window shown what is set and no switch for it,
 * where a paired device may take itself away.
 */

func TestTheSettingsScreenHasEveryWordAndElement(t *testing.T) {
	script, err := assets.ReadFile("assets/js/prefs.js")
	if err != nil {
		t.Fatal(err)
	}

	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	page, _ := assets.ReadFile("assets/index.html")

	start := strings.Index(string(page), `<section class="view view-prefs" data-view="models" hidden>`)
	if start < 0 {
		t.Fatal("no Settings screen on the page")
	}

	end := strings.Index(string(page)[start:], "\n        </section>\n") + start

	keys := map[string]bool{}

	for _, m := range regexp.MustCompile(`'((?:prefs|look|sys2|means|freedom|extras|desk)\.[a-zA-Z0-9.]*[a-zA-Z0-9])'`).FindAllStringSubmatch(string(script), -1) {
		keys[m[1]] = true
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="((?:prefs|look)\.[A-Za-z0-9.]+)"`).FindAllStringSubmatch(string(page), -1) {
		keys[m[1]] = true
	}

	// Keys the script puts together.
	for _, k := range []string{"prefs.m.unsure", "prefs.m.cardSeen", "prefs.m.unread", "prefs.machineUnread", "prefs.machineUnreadCard", "prefs.noKind", "prefs.m.quick", "prefs.m.steady", "prefs.m.slow", "prefs.m.fit.fits", "prefs.m.fit.slow", "prefs.m.fit.toobig",
		"means.ask", "means.granted", "means.important", "freedom.ask", "freedom.granted", "freedom.important", "freedom.everything"} {
		keys[k] = true
	}

	delete(keys, "prefs.m.")
	delete(keys, "prefs.m.fit.")
	delete(keys, "means.")
	delete(keys, "freedom.")

	if len(keys) < 100 {
		t.Fatalf("only %d keys found", len(keys))
	}

	for key := range keys {
		line := regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'(?:[^'\\]|\\.)+'(?:\s*\+\s*'(?:[^'\\]|\\.)+')*,\s*'(?:[^'\\]|\\.)+'`)
		if !line.Match(i18n) {
			t.Errorf("i18n.js has no English and Bulgarian for %s", key)
		}
	}

	// No dash, and nothing shouted, in what the screen says.
	for _, m := range regexp.MustCompile(`'((?:prefs|look)\.[A-Za-z0-9.]+)': \[\s*'((?:[^'\\]|\\.)*)',\s*'((?:[^'\\]|\\.)*)'`).FindAllStringSubmatch(string(i18n), -1) {
		if strings.ContainsAny(m[2]+m[3], "–—!") {
			t.Errorf("%s has a dash or an exclamation mark: %s / %s", m[1], m[2], m[3])
		}
	}

	for _, m := range regexp.MustCompile(`el\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(string(script), -1) {
		if !strings.Contains(string(page)[start:end], `id="`+m[1]+`"`) {
			t.Errorf("prefs.js draws into #%s, which is not on the Settings screen", m[1])
		}
	}

	for _, want := range []string{
		`<script src="/js/prefs.js"></script>`,
		`<button type="button" class="nav-item" data-view="models">`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %s", want)
		}
	}

	// Every choice of how the page looks is on the screen.
	for _, want := range []string{`data-theme-choice="light"`, `data-theme-choice="dark"`, `data-theme-choice="system"`,
		`data-language-choice="bg"`, `data-language-choice="en"`, `data-text-choice="normal"`, `data-text-choice="large"`, `data-text-choice="larger"`,
		`data-asking="ask"`, `data-asking="granted"`, `data-asking="important"`, `data-kind="woman"`, `data-kind="man"`, `data-kind="robot"`} {
		if !strings.Contains(string(page)[start:end], want) {
			t.Errorf("the Settings screen lacks %s", want)
		}
	}

	// Asking nothing at all is not offered here: it stays under Permissions.
	if strings.Contains(string(page)[start:end], `data-asking="everything"`) {
		t.Error("the Settings screen offers never asking")
	}

	// The older settings cards that were under System are under Details here,
	// and the technical lists of models behind the model's own Details.
	more := strings.Index(string(page)[start:end], `id="prefs-more"`)
	if more < 0 {
		t.Fatal("no Details on the Settings screen")
	}

	for _, id := range []string{`id="settings-form"`, `id="provider-rows"`, `id="engine-meta"`, `id="machine-detail"`, `data-i18n="sys.copies"`, `data-i18n="sys.places"`} {
		if !strings.Contains(string(page)[start+more:end], id) {
			t.Errorf("%s is not under Details on the Settings screen", id)
		}
	}

	/*
	 * Review of step 9. The older form under Details holds privacy and the
	 * wake word too and sends every field with each Save; it kept what it
	 * showed once somebody had touched it. So a Save there, later, put back
	 * what the switches above had changed since, private mode switched on
	 * among it. Each side tells the other of a change (the walk presses
	 * through it).
	 */
	older, _ := assets.ReadFile("assets/js/settings.js")

	told := regexp.MustCompile(`window\.addEventListener\('pn-prefs-changed', \(\) => \{\s*touched = false;\s*load\(\);\s*\}\);`)
	if !told.Match(older) {
		t.Error("the older settings form is not refilled when the Settings screen changes a setting")
	}

	if !strings.Contains(string(older), `window.dispatchEvent(new CustomEvent('pn-settings-saved'))`) ||
		!strings.Contains(string(script), `window.addEventListener('pn-settings-saved', () => load())`) ||
		!strings.Contains(string(script), `window.dispatchEvent(new CustomEvent('pn-prefs-changed'))`) {
		t.Error("the Settings screen and the older form do not tell each other of a change")
	}

	/*
	 * Review of step 9, second pass. The size of everything: what is sized
	 * by the window is divided back only at a larger size. Written for
	 * every size, the rule for the terms' card outranked the phone's own
	 * (no height of its own there) and capped it for everybody.
	 */
	css, _ := assets.ReadFile("assets/css/console.css")

	if regexp.MustCompile(`:root\[data-text\] `).Match(css) {
		t.Error("a rule holds at every text size: it must name the larger sizes")
	}

	if !strings.Contains(string(css), "@supports (zoom: 1)") ||
		!regexp.MustCompile(`(?s)@media \(max-width: 560px\) \{\s*:root:is\(\[data-text="large"\], \[data-text="larger"\]\) \.agreement-card \{ max-height: none; \}`).Match(css) {
		t.Error("the terms on a phone get a height of their own at a larger size, or the size is set where it cannot be drawn")
	}

	names := strings.Index(string(page)[start:end], `id="prefs-model-more"`)
	for _, id := range []string{`id="models-list"`, `id="catalogue-list"`, `id="providers-list"`} {
		at := strings.Index(string(page)[start:end], id)
		if at < names || at > more {
			t.Errorf("%s is not behind the model's Details", id)
		}
	}
}

func TestTheSettingsScreenDrawsAndAnswersEachPress(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, _ := assets.ReadFile("assets/js/prefs.js")
	os.WriteFile(filepath.Join(dir, "prefs.js"), src, 0o644)

	page, _ := assets.ReadFile("assets/index.html")
	start := strings.Index(string(page), `<section class="view view-prefs"`)
	end := strings.Index(string(page)[start:], `id="prefs-more"`) + start
	ids := regexp.MustCompile(`id="([a-z0-9-]+)"`).FindAllStringSubmatch(string(page)[start:end], -1)

	list := []string{"prefs-more"}
	for _, m := range ids {
		list = append(list, m[1])
	}

	idsJSON, _ := json.Marshal(list)

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const code = fs.readFileSync(path.join(process.argv[2], 'prefs.js'), 'utf8');
const byId = {};
const prefs = h('div', { class: 'prefs', id: 'prefs' });
byId.prefs = prefs;
const section = h('section', { class: 'view', 'data-view': 'models' }, prefs);
for (const id of `+string(idsJSON)+`) { if (id === 'prefs') continue; const e = h(/^prefs-(models|devices|model-names)$/.test(id) ? 'ul' : (id === 'prefs-wake-form' ? 'form' : 'div'), { id }); byId[id] = e; prefs.appendChild(e); }
for (const level of ['ask', 'granted', 'important']) byId['prefs-asking'].appendChild(h('button', { 'data-asking': level }));
for (const kind of ['woman', 'man', 'robot']) byId['prefs-kind'].appendChild(h('button', { 'data-kind': kind }));
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.replaceChildren = function (...kids) { this.children = []; this.text = ''; for (const k of kids) this.appendChild(k); };
El.prototype.click = function () { if (!this.disabled) fire(this, 'click', { target: this }); };
const navReach = h('button', { class: 'nav-item', 'data-view': 'reach' });
const navPerm = h('button', { class: 'nav-item', 'data-view': 'permissions' });
const went = [];
navReach.addEventListener('click', () => went.push('reach'));
navPerm.addEventListener('click', () => went.push('permissions'));
const body = h('body', {}, section, navReach, navPerm);
const document = { body, documentElement: h('html'), readyState: 'complete', getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
let here = true;
let refuse = '';
let down = false;
let failAtOnce = false;
let unsure = false;
let unread = 0;
const state = { privacy: 'private', asking: 'granted', pace: 1, kind: 'woman', wake: 'Асистент', inUse: 'llama3.2:3b',
    devices: [{ id: 'AB12', name: 'Pixel 8', full: true, paired: '2026-12-01T08:00:00Z', seen: '2026-12-01T08:41:00Z' }, { id: 'CD34', name: '', full: false }], me: null };
const screen = () => ({
    machine: { memory_gb: 16, card_gb: 0, accelerated: false },
    talk: { task: 'talk', where: 'here', model: state.inUse },
    models: [
        { name: 'llama3.2:3b', kind: 'inuse', recommended: true, in_use: state.inUse === 'llama3.2:3b', installed: true, fit: 'fits', speed: 'quick', disk_gb: 2, needs_gb: 3 },
        { name: 'qwen2.5:3b', kind: 'light', in_use: state.inUse === 'qwen2.5:3b', installed: true, fit: 'fits', speed: 'quick', disk_gb: 1.9, needs_gb: 3 },
        { name: 'qwen3:14b', kind: 'large', installed: false, fit: 'slow', speed: 'slow', needs_gb: 9.6, pulling: state.pull === 'coming', pull_failed: state.pull === 'failed' } ],
    privacy: { mode: state.privacy, private: state.privacy === 'private', cloud: state.privacy === 'open', services: 0 },
    asking: state.asking,
    voice: { wake_word: state.wake, kind: state.kind, language: 'bg', pace: state.pace, installed: true },
    profiles: [{ key: 'office', en: 'Office', bg: 'Офис и документи', chosen: true }, { key: 'smallbiz', en: 'Small business', bg: 'Малък бизнес', chosen: true }],
    phone: { devices: state.me ? state.devices.filter((d) => d.id === state.me.id) : state.devices, reach: 'network', outside: false },
    me: state.me || undefined,
});
const posted = [];
const reply = (status, body) => ({ ok: status < 400, status, json: async () => body });
const fetch = async (url, init) => {
    const method = (init && init.method) || 'GET';
    if (method !== 'GET') {
        posted.push(method + ' ' + url + ' ' + (init.body || ''));
        if (refuse) return reply(403, { error: 'no', desk: 'not the window', from: refuse === 'elsewhere' ? 'elsewhere' : undefined });
        const b = init.body ? JSON.parse(init.body) : {};
        if (url === '/api/settings') { if (b.privacy) state.privacy = b.privacy; if (b.voice_pace) state.pace = b.voice_pace; if (b.wake_word !== undefined) state.wake = b.wake_word; }
        if (url === '/api/permissions/freedom') state.asking = b.level;
        if (url === '/api/models/use') state.inUse = b.name;
        if (url === '/api/models/pull') state.pull = failAtOnce ? 'failed' : 'coming';
        if (url === '/api/voice/sex') state.kind = b.sex;
        if (method === 'DELETE') state.devices = state.devices.filter((d) => '/api/paired/' + d.id !== url);
        return reply(200, {});
    }
    if (url === '/api/preferences') {
        if (down) throw new Error('unreachable');
        const v = screen();
        if (unread) { v.machine = { memory_gb: 0, memory_unread: true, card_gb: unread === 2 ? 3 : 0, accelerated: unread === 2 }; v.models[2] = { name: 'qwen3:14b', kind: 'large', installed: false, unsure: true, needs_gb: 9.6 }; }
        if (unsure) { v.machine = { memory_gb: 32, card_gb: 3, accelerated: true }; v.models[2] = { name: 'qwen3:14b', kind: 'large', installed: false, unsure: true, needs_gb: 9.6 }; }
        return reply(200, v);
    }
    return reply(404, {});
};
const bgWords = JSON.parse(fs.readFileSync(path.join(process.argv[2], 'words.json'), 'utf8'));
const enWords = JSON.parse(fs.readFileSync(path.join(process.argv[2], 'english.json'), 'utf8'));
const winListeners = {};
const events = [];
let reloaded = 0;
const window = { pnT: (k, v) => { let s = bgWords[k] || k; for (const [a, b] of Object.entries(v || {})) s = s.split('{' + a + '}').join(b); return s; }, pnLang: () => 'bg',
    pnEnglish: (k) => enWords[k] || k,
    pnDesk: { here: () => here, refused: (s, b) => s === 403 && !!b && b.desk === 'not the window',
        refusedSaying: (s, b) => (s === 403 && b && b.desk === 'not the window' ? bgWords[b.from === 'elsewhere' ? 'desk.fromAway' : 'desk.notHere'] : '') },
    location: { reload() { reloaded += 1; } },
    addEventListener(type, fn) { (winListeners[type] = winListeners[type] || []).push(fn); },
    dispatchEvent(ev) { events.push(ev.type); for (const fn of winListeners[ev.type] || []) fn(ev); } };
global.CustomEvent = class { constructor(type, init) { this.type = type; this.detail = init && init.detail; } };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 14; i++) await tick(); };
const rows = (id) => byId[id].querySelectorAll('li').filter((l) => l.parentNode === byId[id]);
const shown = (id) => !byId[id].hidden;
(async () => {
    new Function('window', 'document', 'fetch', 'localStorage', 'setTimeout', code)(window, document, fetch, localStorage, (fn, ms) => (ms >= 1000 ? 0 : setTimeout(fn, ms)));
    await settle();
    const out = {};
    out.machine = byId['prefs-machine'].textContent;
    out.cards = rows('prefs-models').map((r) => r.textContent);
    out.cardButtons = rows('prefs-models').map((r) => r.querySelectorAll('button').map((b) => b.textContent).join('|'));
    out.private = byId['prefs-private'].getAttribute('aria-pressed') + ' ' + byId['prefs-private-sub'].textContent;
    out.cloud = byId['prefs-cloud'].getAttribute('aria-pressed') + ' ' + byId['prefs-cloud-sub'].textContent;
    out.asking = byId['prefs-asking'].querySelectorAll('button').map((b) => b.getAttribute('data-asking') + '=' + b.getAttribute('aria-pressed')).join(' ');
    out.askingSub = byId['prefs-asking-sub'].textContent;
    out.wake = byId['prefs-wake'].textContent;
    out.kind = byId['prefs-kind'].querySelectorAll('button').map((b) => b.getAttribute('data-kind') + '=' + b.getAttribute('aria-pressed')).join(' ') + ' ' + byId['prefs-kind-sub'].textContent;
    out.paces = byId['prefs-pace'].querySelectorAll('button').map((b) => b.textContent + '=' + b.getAttribute('aria-pressed')).join(' ');
    out.devices = rows('prefs-devices').map((r) => r.textContent);
    out.reach = byId['prefs-reach'].textContent;
    out.windowShows = ['prefs-model', 'prefs-privacy', 'prefs-voice', 'prefs-phone'].every(shown) && !shown('prefs-computer') && !shown('prefs-me') && !shown('prefs-away');

    // Use the other light model; download the large one.
    rows('prefs-models')[1].querySelector('button').click();
    await settle();
    out.cardsAfterUse = rows('prefs-models').map((r) => r.textContent);
    rows('prefs-models')[2].querySelector('button').click();
    await settle();
    out.pulling = rows('prefs-models')[2].textContent + ' / ' + byId['prefs-model-said'].textContent;
    out.pullingButtons = rows('prefs-models')[2].querySelectorAll('button').length;
    out.note = byId['prefs-model-note'].textContent;

    // The download did not finish: said on the card, with the way to try again.
    state.pull = 'failed';
    await window.pnPrefs.load();
    await settle();
    out.pullFailed = rows('prefs-models')[2].textContent;
    state.pull = '';

    // A download that fails at once is not also said to have begun.
    byId['prefs-model-said'].textContent = '';
    failAtOnce = true;
    rows('prefs-models')[2].querySelector('button').click();
    await settle();
    out.failedAtOnce = rows('prefs-models')[2].textContent + ' / ' + byId['prefs-model-said'].textContent;
    failAtOnce = false;
    state.pull = '';

    // A model larger than the card was seen to hold: nothing said of its speed.
    unsure = true;
    await window.pnPrefs.load();
    await settle();
    out.unsure = rows('prefs-models')[2].textContent + ' / ' + byId['prefs-model-note'].textContent;
    unsure = false;

    // The memory could not be read: said, and never as a number.
    for (const [k, v] of [['unread', 1], ['unreadCard', 2]]) {
        unread = v;
        await window.pnPrefs.load();
        await settle();
        out[k] = [byId['prefs-machine'].textContent, byId['prefs-model-note'].textContent, rows('prefs-models')[2].textContent].join(' / ');
    }
    unread = 0;
    await window.pnPrefs.load();
    await settle();

    // The server does not answer: said, over what was read; and read again when it does.
    down = true;
    await window.pnPrefs.load();
    await settle();
    out.downSaid = shown('prefs-failed') && rows('prefs-models').length === 3;
    down = false;
    await window.pnPrefs.load();
    await settle();
    out.upAgain = !shown('prefs-failed');

    // Details: the names, and the older lists are told to load.
    byId['prefs-model-toggle'].click();
    await settle();
    out.names = byId['prefs-model-names'].textContent;
    out.namesShown = shown('prefs-model-more');

    // A company's model: asked about first, nothing posted until the yes.
    const before = posted.length;
    byId['prefs-cloud'].click();
    await settle();
    out.cloudAsked = shown('prefs-cloud-ask') && posted.length === before ? byId['prefs-cloud-ask-text'].textContent : 'posted or not asked';
    byId['prefs-cloud-yes'].click();
    await settle();
    out.afterCloud = byId['prefs-private'].getAttribute('aria-pressed') + ' ' + byId['prefs-cloud'].getAttribute('aria-pressed') + ' ' + shown('prefs-cloud-ask');
    byId['prefs-cloud'].click();
    await settle();
    byId['prefs-private'].click();
    await settle();
    byId['prefs-private'].click();
    await settle();

    byId['prefs-asking'].querySelectorAll('button')[2].click();
    await settle();
    byId['prefs-pace'].querySelectorAll('button')[2].click();
    await settle();
    out.pacesAfter = byId['prefs-pace'].querySelectorAll('button').map((b) => b.getAttribute('aria-pressed')).join(' ');
    byId['prefs-kind'].querySelectorAll('button')[1].click();
    await settle();

    byId['prefs-wake-change'].click();
    await settle();
    out.wakeForm = shown('prefs-wake-form') + ' ' + byId['prefs-wake-input'].value;
    byId['prefs-wake-input'].value = '  Ада, Ada ';
    fire(byId['prefs-wake-form'], 'submit', {});
    await settle();
    out.wakeAfter = byId['prefs-wake'].textContent + ' ' + shown('prefs-wake-form');

    byId['prefs-try'].click();
    await settle();

    // A device is taken away on the second press only.
    const beforeOff = posted.length;
    rows('prefs-devices')[0].querySelector('button').click();
    await settle();
    out.offAsks = (posted.length === beforeOff) + ' ' + rows('prefs-devices')[0].querySelector('button').textContent;
    rows('prefs-devices')[0].querySelector('button').click();
    await settle();
    out.devicesAfter = rows('prefs-devices').map((r) => r.textContent);

    byId['prefs-connect'].click();
    byId['prefs-permissions'].click();
    byId['prefs-more-toggle'].click();
    await settle();
    out.moreShown = shown('prefs-more');
    out.went = went.slice();
    out.events = events.slice();
    out.posted = posted.slice();

    // The window's refusal, in the page's language.
    refuse = 'here';
    byId['prefs-asking'].querySelectorAll('button')[1].click();
    await settle();
    out.refused = byId['prefs-privacy-said'].textContent;
    refuse = '';

    // Not the window: a paired phone that only asks and reads.
    here = false;
    state.me = { id: 'CD34', name: 'Pixel 8', full: false };
    state.devices.push({ id: 'CD34', name: 'Pixel 8', full: false });
    await window.pnPrefs.load();
    await settle();
    out.awayShows = !['prefs-model', 'prefs-privacy', 'prefs-voice', 'prefs-phone'].some(shown) && shown('prefs-computer') && shown('prefs-me') && shown('prefs-away');
    out.awayRead = byId['prefs-read'].querySelectorAll('.prefs-read-row').map((r) => r.querySelector('dt').textContent + ': ' + r.querySelector('dd').textContent);
    out.awayLook = byId['prefs-look-label'].textContent;
    out.me = byId['prefs-me-name'].textContent + ' / ' + byId['prefs-me-sub'].textContent;
    const beforeLeave = posted.length;
    byId['prefs-me-off'].click();
    await settle();
    out.leaveAsks = shown('prefs-me-ask') && posted.length === beforeLeave;
    byId['prefs-me-yes'].click();
    await settle();
    out.left = posted[posted.length - 1] + ' reloaded ' + reloaded;
    out.awayIs = prefs.cls().includes('is-away');

    // A browser on this computer that is not the window: no device card.
    state.me = null;
    await window.pnPrefs.load();
    await settle();
    out.browser = shown('prefs-computer') && !shown('prefs-me') && !shown('prefs-privacy');
    console.log(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`), 0o644)

	// The page's two languages, as pnT and pnEnglish would give them.
	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	words := map[string]string{}
	english := map[string]string{}

	for _, m := range regexp.MustCompile(`'((?:prefs|look|sys2|means|freedom|extras|desk)\.[A-Za-z0-9.]+)': \[\s*'((?:[^'\\]|\\.)*)'(?:\s*\+\s*'(?:[^'\\]|\\.)*')*,\s*'((?:[^'\\]|\\.)*)'`).FindAllStringSubmatch(string(i18n), -1) {
		english[m[1]] = strings.ReplaceAll(m[2], `\'`, `'`)
		words[m[1]] = strings.ReplaceAll(m[3], `\'`, `'`)
	}

	raw, _ := json.Marshal(words)
	os.WriteFile(filepath.Join(dir, "words.json"), raw, 0o644)

	raw, _ = json.Marshal(english)
	os.WriteFile(filepath.Join(dir, "english.json"), raw, 0o644)

	run, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, run)
	}

	var out struct {
		Machine, Private, Cloud, Asking, AskingSub, Wake, Kind, Paces, Reach, Pulling, Names string
		Note, PullFailed, FailedAtOnce, Unsure, Unread, UnreadCard                           string
		PullingButtons                                                                       int
		DownSaid, UpAgain                                                                    bool
		CloudAsked, AfterCloud, PacesAfter, WakeForm, WakeAfter, OffAsks, Refused            string
		AwayLook, Me, Left                                                                   string
		Cards, CardButtons, Devices, CardsAfterUse, DevicesAfter, Went, Events, Posted       []string
		AwayRead                                                                             []string
		WindowShows, NamesShown, MoreShown, AwayShows, LeaveAsks, AwayIs, Browser            bool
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

	expect("the machine in words, with no card claimed absent", out.Machine == "Този компютър: 16 GB памет, не е засечена видеокарта в употреба", out.Machine)
	expect("why a larger model is said slow", strings.HasPrefix(out.Note, "Видеокарта се вижда тук едва след като модел е отговорил на нея."), out.Note)
	expect("the card in use", len(out.Cards) == 3 && out.Cards[0] == "ПрепоръчанПасва на този компютър● В употребаСкорост: бърз · 2,0 GB на диска", out.Cards)
	expect("another light model", len(out.Cards) == 3 && out.Cards[1] == "Друг лек моделПасва на този компютърИзползвайСкорост: бърз · 1,9 GB на диска", out.Cards)
	expect("a large model to download", len(out.Cards) == 3 && out.Cards[2] == "Голям моделЩе е бавен тукИзтеглиСкорост: бавен · иска около 9,6 GB памет", out.Cards)
	expect("one thing to press on each card", len(out.CardButtons) == 3 && out.CardButtons[0] == "" && out.CardButtons[1] == "Използвай" && out.CardButtons[2] == "Изтегли", out.CardButtons)
	expect("no model's own name on a card", !strings.Contains(strings.Join(out.Cards, " "), "llama") && !strings.Contains(strings.Join(out.Cards, " "), "qwen"), out.Cards)
	expect("private mode on", out.Private == "true Разговорите, паметта и файловете ви остават на този компютър.", out.Private)
	expect("a company's model off, none connected", strings.HasPrefix(out.Cloud, "false За трудни задачи, с ваш ключ. Още няма свързана услуга"), out.Cloud)
	expect("how much it asks", out.Asking == "ask=false granted=true important=false" && strings.HasPrefix(out.AskingSub, "Прави това, което вече сте позволили"), []string{out.Asking, out.AskingSub})
	expect("the wake word", out.Wake == "„Асистент“", out.Wake)
	expect("the voice", out.Kind == "woman=true man=false robot=false български", out.Kind)
	expect("the paces", out.Paces == "0,9×=false 1,0×=true 1,2×=false", out.Paces)
	expect("the devices", len(out.Devices) == 2 && strings.HasPrefix(out.Devices[0], "Pixel 8свързан · може и да решава · последно тук ") && strings.HasSuffix(out.Devices[0], "Изключи") &&
		out.Devices[1] == "Устройство без имесвързан · само пита и чете · още не се е свързвалИзключи", out.Devices)
	expect("how far it is reached", out.Reach == "от свързаните устройства, само в домашната мрежа", out.Reach)
	expect("the window sees its four cards", out.WindowShows, out.WindowShows)
	expect("the other model is in use after Use", len(out.CardsAfterUse) == 3 && strings.Contains(out.CardsAfterUse[1], "● В употреба") && strings.Contains(out.CardsAfterUse[0], "Използвай"), out.CardsAfterUse)
	expect("a download said, and nothing more to press on its card", strings.Contains(out.Pulling, "изтегля се") && strings.Contains(out.Pulling, "Изтеглянето започна") && out.PullingButtons == 0,
		[]any{out.Pulling, out.PullingButtons})
	expect("a download that did not finish", strings.Contains(out.PullFailed, "Изтеглянето не завърши. Опитайте отново.") && strings.Contains(out.PullFailed, "Изтегли") && !strings.Contains(out.PullFailed, "изтегля се"), out.PullFailed)
	expect("a download that failed at once is not said to have begun", strings.Contains(out.FailedAtOnce, "Изтеглянето не завърши") && !strings.Contains(out.FailedAtOnce, "Изтеглянето започна"), out.FailedAtOnce)
	expect("larger than the card was seen to hold: not called slow", strings.Contains(out.Unsure, "Още не се знае дали ще е бърз тук") && !strings.Contains(out.Unsure, "бавен") &&
		strings.Contains(out.Unsure, "Досега на видеокартата са засечени 3 GB"), out.Unsure)
	expect("memory that could not be read", strings.HasPrefix(out.Unread, "Този компютър: паметта не можа да се прочете, не е засечена видеокарта в употреба / Паметта на този компютър не можа да се прочете") &&
		!strings.Contains(out.Unread, "0 GB") && strings.Contains(out.Unread, "Още не се знае дали ще е бърз тук"), out.Unread)
	expect("memory that could not be read, with a card", strings.HasPrefix(out.UnreadCard, "Този компютър: паметта не можа да се прочете, 3 GB на видеокартата / Паметта") &&
		!strings.Contains(out.UnreadCard, " 0 GB"), out.UnreadCard)
	expect("a server that does not answer is said, and read again", out.DownSaid && out.UpAgain, []bool{out.DownSaid, out.UpAgain})
	expect("the names behind Details", out.NamesShown && strings.Contains(out.Names, "Препоръчан: llama3.2:3b") && strings.Contains(out.Names, "Голям модел: qwen3:14b"), out.Names)
	expect("a company's model asked about before anything is posted", strings.HasPrefix(out.CloudAsked, "Когато това е включено, това, което питате, може да се изпраща на фирмата"), out.CloudAsked)
	expect("after the yes", out.AfterCloud == "false true false", out.AfterCloud)
	expect("the pace chosen", out.PacesAfter == "false false true", out.PacesAfter)
	expect("the wake word's form", out.WakeForm == "true Асистент" && out.WakeAfter == "„Ада, Ada“ false", []string{out.WakeForm, out.WakeAfter})
	expect("a device is asked about first", out.OffAsks == "true Да, изключи", out.OffAsks)
	expect("the device taken away", len(out.DevicesAfter) == 1 && strings.HasPrefix(out.DevicesAfter[0], "Устройство без име"), out.DevicesAfter)
	expect("the ways on", out.MoreShown && len(out.Went) == 2 && out.Went[0] == "reach" && out.Went[1] == "permissions", out.Went)
	events := strings.Join(out.Events, " ")
	// Privacy four times and the wake word once; not the pace, the voice,
	// the model or a device, which the older form does not hold.
	expect("the older cards are told to load, and of a change to what they hold too", strings.Contains(events, "pn-prefs-models") && strings.HasSuffix(events, "pn-prefs-more") &&
		strings.Count(events, "pn-prefs-changed") == 5, out.Events)

	wantPosts := []string{
		`POST /api/models/use {"name":"qwen2.5:3b"}`,
		`POST /api/models/pull {"name":"qwen3:14b"}`,
		`POST /api/models/pull {"name":"qwen3:14b"}`,
		`POST /api/settings {"privacy":"open"}`,
		`POST /api/settings {"privacy":"research"}`,
		`POST /api/settings {"privacy":"private"}`,
		`POST /api/settings {"privacy":"research"}`,
		`POST /api/permissions/freedom {"level":"important"}`,
		`POST /api/settings {"voice_pace":1.2}`,
		`POST /api/voice/sex {"sex":"man"}`,
		`POST /api/settings {"wake_word":"Ада, Ada"}`,
		`POST /api/speak {"text":"Здравейте. Така звучи гласът ми.","wait":true}`,
		`DELETE /api/paired/AB12`,
	}

	if len(out.Posted) != len(wantPosts) {
		t.Errorf("posted %d things, want %d: %q", len(out.Posted), len(wantPosts), out.Posted)
	}

	for i, w := range wantPosts {
		if i < len(out.Posted) && strings.TrimSpace(out.Posted[i]) != w {
			t.Errorf("post %d: %q, want %q", i, out.Posted[i], w)
		}
	}

	expect("the window's refusal in Bulgarian", strings.HasPrefix(out.Refused, "Не може от тази страница."), out.Refused)
	expect("not the window: what is set, and itself", out.AwayShows && out.AwayIs, out.AwayShows)
	expect("not the window: read only", len(out.AwayRead) == 6 &&
		out.AwayRead[0] == "Модел за разговор: Друг лек модел" && out.AwayRead[1] == "Частен режим: изключен" && out.AwayRead[2] == "Облачен модел, по желание: не е разрешен" &&
		out.AwayRead[3] == "Кога да ви питам: Само за важното" && out.AwayRead[4] == "Профили: Офис и документи, Малък бизнес" &&
		out.AwayRead[5] == "Достъп до асистента: от свързаните устройства, само в домашната мрежа", out.AwayRead)
	expect("not the window: how this device looks", out.AwayLook == "Вид на това устройство", out.AwayLook)
	expect("the device itself", out.Me == "Pixel 8 / Свързано с асистента. Може да пита и да чете.", out.Me)
	expect("leaving is asked about first", out.LeaveAsks, out.LeaveAsks)
	expect("the device takes itself away and the page is read again", out.Left == "DELETE /api/paired/me  reloaded 1", out.Left)
	expect("a browser here that is not the window has no device card", out.Browser, out.Browser)
}

/*
 * At the start of the program the Settings screen asks for nothing: it is
 * read when it is opened. Reading it asks the program that runs models,
 * which can take seconds to answer or to refuse, and the Windows window
 * check of 08.12.2026 met a first-run question that stayed while the page's
 * first requests waited. With an observer (the real page) the screen is
 * read whenever it stops being hidden; without one, on a press of its way
 * in.
 */
func TestTheSettingsScreenAsksNothingUntilItIsOpened(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, _ := assets.ReadFile("assets/js/prefs.js")
	os.WriteFile(filepath.Join(dir, "prefs.js"), src, 0o644)

	page, _ := assets.ReadFile("assets/index.html")
	start := strings.Index(string(page), `<section class="view view-prefs"`)
	end := strings.Index(string(page)[start:], `id="prefs-more"`) + start

	list := []string{"prefs-more"}
	for _, m := range regexp.MustCompile(`id="([a-z0-9-]+)"`).FindAllStringSubmatch(string(page)[start:end], -1) {
		list = append(list, m[1])
	}

	idsJSON, _ := json.Marshal(list)

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const code = fs.readFileSync(path.join(process.argv[2], 'prefs.js'), 'utf8');
const byId = {};
const prefs = h('div', { class: 'prefs', id: 'prefs' });
byId.prefs = prefs;
const section = h('section', { class: 'view', 'data-view': 'models', hidden: '' }, prefs);
for (const id of `+string(idsJSON)+`) { if (id === 'prefs') continue; const e = h('div', { id }); byId[id] = e; prefs.appendChild(e); }
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.replaceChildren = function (...kids) { this.children = []; this.text = ''; for (const k of kids) this.appendChild(k); };
El.prototype.click = function () { fire(this, 'click', { target: this }); };
const nav = h('button', { class: 'nav-item', 'data-view': 'models' });
const body = h('body', {}, section, nav);
const document = { body, documentElement: h('html'), readyState: 'complete', getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
let asked = 0;
const fetch = async (url) => { if (url === '/api/preferences') asked += 1; return { ok: true, status: 200, json: async () => ({ machine: {}, talk: {}, models: [], privacy: {}, asking: 'ask', voice: {}, phone: { devices: [] } }) }; };
const window = { pnT: (k) => k, pnLang: () => 'en', pnDesk: { here: () => true }, addEventListener() {}, dispatchEvent() {} };
global.CustomEvent = class { constructor(type) { this.type = type; } };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 10; i++) await tick(); };
(async () => {
    const out = {};
    // Without an observer: read on a press of the way in.
    new Function('window', 'document', 'fetch', 'localStorage', 'setTimeout', 'MutationObserver', code)(window, document, fetch, localStorage, () => 0, undefined);
    await settle();
    out.atStart = asked;
    section.hidden = false;
    nav.click();
    await settle();
    out.afterOpening = asked;

    // With one, as in the real page: read when it stops being hidden.
    asked = 0;
    section.hidden = true;
    let seen = null;
    class Observer { constructor(fn) { seen = fn; } observe(target, what) { out.observes = target === section && what.attributeFilter.join() === 'hidden'; } }
    new Function('window', 'document', 'fetch', 'localStorage', 'setTimeout', 'MutationObserver', code)(window, document, fetch, localStorage, () => 0, Observer);
    await settle();
    out.atStartObserved = asked;
    seen();
    await settle();
    out.hiddenChangeWhileHidden = asked;
    section.hidden = false;
    seen();
    await settle();
    out.afterShown = asked;
    console.log(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`), 0o644)

	run, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, run)
	}

	var out struct {
		AtStart, AfterOpening, AtStartObserved, HiddenChangeWhileHidden, AfterShown int
		Observes                                                                    bool
	}

	if err := json.Unmarshal(run, &out); err != nil {
		t.Fatalf("%v\n%s", err, run)
	}

	if out.AtStart != 0 || out.AtStartObserved != 0 {
		t.Errorf("the screen was read %d and %d times before it was opened", out.AtStart, out.AtStartObserved)
	}

	if out.AfterOpening != 1 {
		t.Errorf("read %d times on a press of its way in", out.AfterOpening)
	}

	if !out.Observes || out.HiddenChangeWhileHidden != 0 || out.AfterShown != 1 {
		t.Errorf("with an observer: observes %v, read %d times while hidden and %d once shown", out.Observes, out.HiddenChangeWhileHidden, out.AfterShown)
	}
}
