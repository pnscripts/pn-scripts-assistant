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
 * Empty places and errors (interface 2.0, the States boards of the mock-up;
 * states.js, console.js, memory.js). An empty conversation offers examples
 * that go into the box and are never sent by themselves; a turn without an
 * answer says the conversation is kept, with Try again and a lighter model,
 * the program's reason behind Details; a page that cannot reach the program
 * says so in a card with when it last could, and only a request that never
 * reached the program counts (an answer, even a refusal, means it is there);
 * an empty memory and an empty record each say what will appear and the
 * next step, and a search or a filter that finds nothing says only that.
 */

func TestTheStatesHaveEveryWordAndElement(t *testing.T) {
	script, err := assets.ReadFile("assets/js/states.js")
	if err != nil {
		t.Fatal(err)
	}

	console, _ := assets.ReadFile("assets/js/console.js")
	memory, _ := assets.ReadFile("assets/js/memory.js")
	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	page, _ := assets.ReadFile("assets/index.html")

	keys := map[string]bool{}

	for _, src := range [][]byte{script, console, memory} {
		for _, m := range regexp.MustCompile(`(?:T|words)\('((?:states|mem)\.[A-Za-z0-9.]+)'`).FindAllStringSubmatch(string(src), -1) {
			keys[m[1]] = true
		}
	}

	for _, m := range regexp.MustCompile(`'(states\.ex\.[a-z]+)'`).FindAllStringSubmatch(string(script), -1) {
		keys[m[1]] = true
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="(states\.[A-Za-z0-9.]+)"`).FindAllStringSubmatch(string(page), -1) {
		keys[m[1]] = true
	}

	if len(keys) < 20 {
		t.Fatalf("found only %d keys; the scan is broken", len(keys))
	}

	for key := range keys {
		line := regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'[^']+',\s*'[^']+'`)
		if !line.Match(i18n) {
			t.Errorf("i18n.js has no English and Bulgarian for %s", key)
		}
	}

	for _, m := range regexp.MustCompile(`getElementById\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(string(script), -1) {
		if !strings.Contains(string(page), `id="`+m[1]+`"`) {
			t.Errorf("states.js draws into #%s, which is not on the page", m[1])
		}
	}

	for _, id := range []string{"boot", "offline-card", "offline-retry", "offline-last", "mem-first", "mem-actions-first"} {
		if !strings.Contains(string(page), `id="`+id+`"`) {
			t.Errorf("#%s is not on the page", id)
		}
	}

	// The offline card starts hidden; Add a folder leads to Documents.
	if !regexp.MustCompile(`id="offline-card"[^>]*hidden`).Match(page) {
		t.Error("the offline card does not start hidden")
	}

	if !strings.Contains(string(page), `id="mem-first-folder" data-view="documents"`) {
		t.Error("Add a folder on the empty memory does not lead to Documents")
	}

	at := func(s string) int { return strings.Index(string(page), s) }

	conn, states, cons := at(`<script src="/js/connection.js"></script>`), at(`<script src="/js/states.js"></script>`), at(`<script src="/js/console.js"></script>`)
	if conn < 0 || states < 0 || cons < 0 || !(conn < states && states < cons) {
		t.Errorf("states.js must load after connection.js and before console.js (%d, %d, %d)", conn, states, cons)
	}

	// The old fallbacks are gone from the page's words.
	for _, gone := range []string{"'mem.empty':", "'mem.noActions':"} {
		if strings.Contains(string(i18n), gone) {
			t.Errorf("i18n.js still has %s, which nothing says any more", gone)
		}
	}
}

func TestTheStatesScriptDrawsEmptyErrorAndOffline(t *testing.T) {
	got := runStates(t, `
const out = {};
// The empty conversation: a heading, a line, four examples; a press hands
// the example's words over and sends nothing.
const boot = h('div', { id: 'boot', class: 'boot' }, h('p', { class: 'boot-sub' }));
const picked = [];
states.emptyConversation(boot, (text) => picked.push(text));
out.convTitle = boot.querySelectorAll('.empty-conv-title').map((e) => e.textContent);
out.examples = boot.querySelectorAll('button').map((b) => b.textContent);
out.bootClass = boot.attrs.class;
boot.querySelectorAll('button')[1].click();
out.picked = picked;
out.oldLineGone = boot.querySelectorAll('p').every((p) => !p.classList.contains('boot-sub'));

// A failed turn: label, title, kept, both actions, the reason behind Details.
const tries = [];
let lighter = 0;
const card = states.failedTurn('model unreachable (ollama)', { retry: (c) => tries.push(c), lighter: () => { lighter++; } });
out.cardRole = card.getAttribute('role');
out.cardText = card.querySelectorAll('p').filter((p) => !p.classList.contains('turn-failed-reason')).map((p) => p.textContent);
out.buttons = card.querySelectorAll('button').map((b) => b.textContent);
out.reasonInDetails = card.querySelectorAll('details').map((d) => d.textContent);
const again = card.querySelectorAll('button')[0];
again.click();
out.retriedWithCard = tries.length === 1 && tries[0] === card;
out.retryDisabled = again.disabled === true;
card.querySelectorAll('button')[1].click();
out.lighter = lighter;
out.noReasonNoDetails = states.failedTurn('', { retry: () => {} }).querySelectorAll('details').length;

// Offline: hidden until a read fails; never reached yet says so; a read that
// answers hides it, keeps when, and says the link is back once.
const off = states.offline;
off.wire(async () => { retried++; off.reached(true, new Date()); });
out.startHidden = byId['offline-card'].hidden;
off.reached(false);
out.downNever = byId['offline-card'].hidden ? '' : byId['offline-last'].textContent;
const seen = new Date();
seen.setHours(8, 41, 0, 0);
off.reached(true, seen);
off.reached(true, seen);
out.upHidden = byId['offline-card'].hidden;
out.back = backs;
off.reached(false);
out.downSeen = byId['offline-last'].textContent;
out.isDown = off.isDown();
byId['offline-retry'].click();
await settle();
out.retried = retried;
out.afterRetryHidden = byId['offline-card'].hidden;
out.back2 = backs;
console.log(JSON.stringify(out));
`)

	var convTitle, examples, picked, cardText, buttons, reasons []string

	for k, v := range map[string]*[]string{"convTitle": &convTitle, "examples": &examples, "picked": &picked,
		"cardText": &cardText, "buttons": &buttons, "reasonInDetails": &reasons} {
		if err := json.Unmarshal(got[k], v); err != nil {
			t.Fatalf("%s: %v (%s)", k, err, got[k])
		}
	}

	want := func(k, v string) {
		t.Helper()

		if string(got[k]) != v {
			t.Errorf("%s = %s, want %s", k, got[k], v)
		}
	}

	if strings.Join(convTitle, "|") != "states.convTitle" {
		t.Errorf("the empty conversation's heading is %v", convTitle)
	}

	if strings.Join(examples, "|") != "states.ex.remind|states.ex.find|states.ex.translate|states.ex.remember" {
		t.Errorf("the examples are %v", examples)
	}

	if strings.Join(picked, "|") != "states.ex.find" {
		t.Errorf("pressing the second example handed over %v", picked)
	}

	want("oldLineGone", "true")

	if !strings.Contains(string(got["bootClass"]), "empty-conv") {
		t.Errorf("the empty conversation is not marked: %s", got["bootClass"])
	}

	want("cardRole", `"alert"`)

	if strings.Join(cardText, "|") != "states.failedTitle|states.failedText" {
		t.Errorf("the failed turn says %v", cardText)
	}

	if strings.Join(buttons, "|") != "states.retry|states.lighter" {
		t.Errorf("the failed turn offers %v", buttons)
	}

	if len(reasons) != 1 || !strings.Contains(reasons[0], "states.details") || !strings.Contains(reasons[0], "model unreachable (ollama)") {
		t.Errorf("the reason is not behind Details: %v", reasons)
	}

	want("retriedWithCard", "true")
	want("retryDisabled", "true")
	want("lighter", "1")
	want("noReasonNoDetails", "0")
	want("startHidden", "true")
	want("downNever", `"states.offlineLast{\"when\":\"states.never\"}"`)
	want("upHidden", "true")
	want("back", "1")
	want("downSeen", `"states.offlineLast{\"when\":\"states.today{\\\"time\\\":\\\"08:41\\\"}\"}"`)
	want("isDown", "true")
	want("retried", "1")
	want("afterRetryHidden", "true")
	want("back2", "2")
}

// runStates runs states.js on a stand-in document holding the offline card
// and hands the script its pnStates as states.
func runStates(t *testing.T, script string) map[string]json.RawMessage {
	t.Helper()

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, err := assets.ReadFile("assets/js/states.js")
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(dir, "states.js"), src, 0o644)
	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const code = fs.readFileSync(path.join(process.argv[2], 'states.js'), 'utf8');
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.click = function () { if (!this.disabled) fire(this, 'click', { target: this }); };
El.prototype.remove = function () { const p = this.parentNode; if (p) p.children = p.children.filter((c) => c !== this); this.parentNode = null; };
const byId = {};
for (const id of ['offline-card', 'offline-last', 'offline-retry']) byId[id] = h(id === 'offline-retry' ? 'button' : 'div', { id });
byId['offline-card'].hidden = true;
const html = h('html', { lang: 'en' });
const document = { documentElement: html, getElementById: (id) => byId[id] || null, createElement: (t) => h(t) };
let backs = 0;
let retried = 0;
const window = { pnT: (k, v) => k + (v ? JSON.stringify(v) : ''),
    addEventListener() {}, dispatchEvent(e) { if (e.type === 'pn-reconnected') backs++; } };
class Event { constructor(type) { this.type = type; } }
new Function('window', 'document', 'Event', code)(window, document, Event);
const states = window.pnStates;
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 6; i++) await tick(); };
(async () => {
`+script+`
})().catch((e) => { console.log(JSON.stringify({ error: String(e && e.stack || e) })); });
`), 0o644)

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}

	var got map[string]json.RawMessage
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if e, ok := got["error"]; ok {
		t.Fatalf("the page script failed: %s", e)
	}

	return got
}

// consoleFunction cuts one top-level function out of console.js, from its
// line to the closing brace at the start of a line.
func consoleFunction(t *testing.T, src, head string) string {
	t.Helper()

	start := strings.Index(src, "\n"+head)
	if start < 0 {
		t.Fatalf("console.js has no %q", head)
	}

	end := strings.Index(src[start+1:], "\n}\n")
	if end < 0 {
		t.Fatalf("no end for %q", head)
	}

	return src[start+1 : start+1+end+2]
}

/*
 * In console.js: a request that never reached the program is marked
 * offline, an answer (even a refusal) and a stop on purpose are not; a turn
 * that failed puts the card where the answer would be, Try again takes the
 * message and the card away and sends the same words, and only a turn that
 * could not reach the program shows the offline card.
 */
func TestTheConversationSaysAFailedTurnAndNoConnection(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	raw, err := assets.ReadFile("assets/js/console.js")
	if err != nil {
		t.Fatal(err)
	}

	src := string(raw)
	parts := consoleFunction(t, src, "async function reach(") + "\n" +
		consoleFunction(t, src, "function failedTurn(") + "\n" +
		consoleFunction(t, src, "function drawEmptyConversation(")

	// The places that call them, so the functions above are the ones used.
	for _, call := range []string{
		"const res = await reach(path, { headers: { Accept: 'application/json' } });",
		"const res = await reach(path, {\n            method: 'POST',",
		"failedTurn(text, yours, err);",
		"const yours = addMessage('you', text, { cssClass: 'you' });",
		"if (window.pnStates) window.pnStates.offline.reached(true);",
		"if (err && err.offline && window.pnStates) window.pnStates.offline.reached(false);",
		"drawEmptyConversation();\n    if (window.pnStates) window.pnStates.offline.wire(refreshStatus);",
	} {
		if !strings.Contains(src, call) {
			t.Errorf("console.js no longer has %q", call)
		}
	}

	if strings.Contains(src, "addMessage(state.brainName, words('cc.newConversationSaid'),\n            { cssClass: 'brain' });\n    },") {
		t.Error("a new conversation still opens with a line put in the assistant's mouth")
	}

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "parts.js"), []byte(parts), 0o644)
	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const parts = fs.readFileSync(path.join(process.argv[2], 'parts.js'), 'utf8');
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.remove = function () { const p = this.parentNode; if (p) p.children = p.children.filter((c) => c !== this); this.parentNode = null; };
El.prototype.click = function () { if (!this.disabled) fire(this, 'click', { target: this }); };
El.prototype.dispatchEvent = function (e) { fire(this, e.type, {}); };
const transcript = h('div', { id: 'transcript' });
const input = h('textarea', { id: 'input' });
input.value = '';
const byId = { transcript, input, boot: h('div', { id: 'boot' }) };
const el = (id) => byId[id] || null;
const words = (k) => k;
const state = { busy: false };
const sent = [];
const send = (text) => { sent.push(text); };
const addMessage = (who, text, o) => { const m = h('div', { class: 'msg ' + (o && o.cssClass || '') }); m.textContent = text; transcript.appendChild(m); return m; };
const clearBoot = () => {};
const shownViews = [];
const settings = h('button', { class: 'nav-item', 'data-view': 'models' });
on(settings, 'click', () => shownViews.push('models'));
const document = { getElementById: el, createElement: (t) => h(t), querySelector: (s) => (s === '.nav-item[data-view="models"]' ? settings : null) };
let offline = [];
let inputEvents = 0;
on(input, 'input', () => inputEvents++);
const window = {};
class Event { constructor(type) { this.type = type; } }
const code = fs.readFileSync(path.join(process.argv[2], 'states.js'), 'utf8');
new Function('window', 'document', 'Event', code)(Object.assign(window, { pnT: (k) => k, addEventListener() {}, dispatchEvent() {} }), document, Event);
const realOffline = window.pnStates.offline.reached;
window.pnStates.offline.reached = (ok) => offline.push(ok);
let answer;
const fetch = async (p, init) => { if (answer instanceof Error) throw answer; return answer; };
const run = new Function('el', 'words', 'state', 'send', 'addMessage', 'clearBoot', 'document', 'window', 'fetch', 'Event',
    parts + '; return { reach, failedTurn, drawEmptyConversation };');
const f = run(el, words, state, send, addMessage, clearBoot, document, window, fetch, Event);
(async () => {
    const out = {};
    // Never reached: offline. A refusal: the answer comes back. Stopped: not offline.
    answer = new TypeError('Failed to fetch');
    try { await f.reach('/api/status', {}); } catch (e) { out.lost = { offline: e.offline === true, message: e.message }; }
    answer = { ok: false, status: 403 };
    out.refusal = (await f.reach('/api/status', {})).status;
    answer = Object.assign(new Error('stopped'), { name: 'AbortError' });
    try { await f.reach('/api/chat', {}); } catch (e) { out.stopped = { name: e.name, offline: e.offline === true }; }

    // A failed turn: the card after the message; Try again takes both away and sends again.
    const yours = addMessage('you', 'What is due on Friday?', { cssClass: 'you' });
    f.failedTurn('What is due on Friday?', yours, new Error('model unreachable'));
    out.afterFail = transcript.children.map((c) => c.attrs.class);
    out.offlineAfterModelFault = offline.slice();
    const card = transcript.children[1];
    card.querySelectorAll('button')[1].click();
    out.views = shownViews;
    // Busy with something else: nothing sent, the button can be pressed again.
    state.busy = true;
    card.querySelectorAll('button')[0].click();
    out.busySent = sent.length;
    out.busyEnabled = card.querySelectorAll('button')[0].disabled !== true;
    state.busy = false;
    card.querySelectorAll('button')[0].click();
    out.sent = sent;
    out.afterRetry = transcript.children.length;

    // A turn that could not reach the program: the offline card too.
    const lost = Object.assign(new Error('states.offlineShort'), { offline: true });
    f.failedTurn('Hello', addMessage('you', 'Hello', { cssClass: 'you' }), lost);
    out.offlineAfterLost = offline.slice();

    // The empty conversation: an example goes into the box, nothing is sent.
    f.drawEmptyConversation();
    byId.boot.querySelectorAll('button')[0].click();
    out.box = input.value;
    out.inputEvents = inputEvents;
    out.sentAfterExample = sent.length;
    out.focused = focused === input;
    console.log(JSON.stringify(out));
})().catch((e) => console.log(JSON.stringify({ error: String(e && e.stack || e) })));
`), 0o644)

	states, _ := assets.ReadFile("assets/js/states.js")
	os.WriteFile(filepath.Join(dir, "states.js"), states, 0o644)

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}

	var got map[string]json.RawMessage
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if e, ok := got["error"]; ok {
		t.Fatalf("the page script failed: %s", e)
	}

	for k, v := range map[string]string{
		"lost":                   `{"offline":true,"message":"states.offlineShort"}`,
		"refusal":                `403`,
		"stopped":                `{"name":"AbortError","offline":false}`,
		"afterFail":              `["msg you","msg turn-failed"]`,
		"offlineAfterModelFault": `[]`,
		"views":                  `["models"]`,
		"busySent":               `0`,
		"busyEnabled":            `true`,
		"sent":                   `["What is due on Friday?"]`,
		"afterRetry":             `0`,
		"offlineAfterLost":       `[false]`,
		"box":                    `"states.ex.remind"`,
		"inputEvents":            `1`,
		"sentAfterExample":       `1`,
		"focused":                `true`,
	} {
		if string(got[k]) != v {
			t.Errorf("%s = %s, want %s", k, got[k], v)
		}
	}
}

/*
 * The Memory screen with nothing in it: the first-time card with Add a
 * folder, and in What I did the card saying what will appear; a search or a
 * filter that finds nothing says only that, without the first-time card.
 */
func TestTheMemoryScreenSaysWhatIsEmpty(t *testing.T) {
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
const fetch = async (url) => {
    if (url === '/api/lessons') return reply(200, []);
    if (url.startsWith('/api/memory/facts')) return reply(200, { facts: [], total: 0, matching: 0 });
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
    byId['mem-export'].hidden = false; // on the page it is shown
    window.pnMemoryScreen.refresh();
    await settle();
    const seen = (id) => (byId[id].hidden ? '' : (byId[id].textContent || 'shown'));
    out.first = seen('mem-first');
    out.empty = seen('mem-empty');
    // Nothing to write out yet (audit 15.12.2026).
    out.exportEmpty = seen('mem-export');
    out.didFirst = seen('mem-actions-first');
    out.didEmpty = seen('mem-actions-empty');
    byId['mem-search'].value = 'lease';
    await window.pnMemoryScreen.facts();
    out.searchFirst = seen('mem-first');
    out.searchEmpty = seen('mem-empty');
    fire(byId['mem-kinds'], 'click', { target: filesChip });
    await settle();
    out.kindFirst = seen('mem-actions-first');
    out.kindEmpty = seen('mem-actions-empty');
    fire(byId['mem-kinds'], 'click', { target: allChip });
    await settle();
    out.allFirst = seen('mem-actions-first');
    actionsFail = true;
    fire(byId['mem-kinds'], 'click', { target: allChip });
    await settle();
    out.failFirst = seen('mem-actions-first');
    console.log(JSON.stringify(out));
})().catch((e) => console.log(JSON.stringify({ error: String(e && e.stack || e) })));
`), 0o644)

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}

	var got map[string]json.RawMessage
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if e, ok := got["error"]; ok {
		t.Fatalf("the page script failed: %s", e)
	}

	for k, v := range map[string]string{
		"first":       `"shown"`,
		"empty":       `""`,
		"didFirst":    `"shown"`,
		"didEmpty":    `""`,
		"searchFirst": `""`,
		"searchEmpty": `"mem.emptyFound"`,
		"kindFirst":   `""`,
		"kindEmpty":   `"mem.noActionsKind"`,
		"allFirst":    `"shown"`,
		"failFirst":   `""`,
		"exportEmpty": `""`,
	} {
		if string(got[k]) != v {
			t.Errorf("%s = %s, want %s", k, got[k], v)
		}
	}
}
