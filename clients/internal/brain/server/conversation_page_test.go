package server

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/speech"
)

/*
 * The conversation screen, finished (interface 2.0 step 11; the boards Main,
 * PhoneLight and MenuPhoneLight of the mock-up; answer.js, palette.js,
 * phone.js, console.js, console.css).
 *
 * Under a finished answer: Copy, Repeat, Read aloud. The commands behind
 * Ctrl+K: every section, a new conversation, the search, the theme, the
 * language, the way to private mode. On a phone: an icon over each tab and a
 * count where the program counts, the counts in words on the menu screen,
 * the block of a connected device with the way to disconnect it, and the
 * head's two lines each in a row of its own.
 */

func TestTheConversationStepHasEveryWordAndElement(t *testing.T) {
	page := readAsset(t, "index.html")
	i18n := readAsset(t, filepath.Join("js", "i18n.js"))
	css := readAsset(t, filepath.Join("css", "console.css"))

	scripts := map[string]string{}
	for _, name := range []string{"answer.js", "palette.js", "phone.js"} {
		scripts[name] = readAsset(t, filepath.Join("js", name))
	}

	keys := map[string]bool{}

	for _, src := range scripts {
		for _, m := range regexp.MustCompile(`'((?:ans|cmdk|phone)\.[A-Za-z0-9.]+)'`).FindAllStringSubmatch(src, -1) {
			keys[m[1]] = true
		}
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="((?:ans|cmdk|phone)\.[A-Za-z0-9.]+)"`).FindAllStringSubmatch(page, -1) {
		keys[m[1]] = true
	}

	if len(keys) < 40 {
		t.Fatalf("found only %d keys; the scan is broken", len(keys))
	}

	for key := range keys {
		// A prefix other keys are built on ('look.' + choice) is not a key.
		if strings.HasSuffix(key, ".") {
			continue
		}

		if en, bg := strings2(t, i18n, key); en == "" || !cyrillic.MatchString(bg) {
			// The one string that is the same in both languages but for
			// its first word is still Bulgarian; nothing may be missing.
			t.Errorf("%s: %q / %q", key, en, bg)
		}
	}

	// What the scripts draw into is on the page.
	for name, src := range scripts {
		for _, m := range regexp.MustCompile(`el\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(src, -1) {
			if !strings.Contains(page, `id="`+m[1]+`"`) {
				t.Errorf("%s uses #%s, which is not on the page", name, m[1])
			}
		}
	}

	// The order they load in: the answer's row before the conversation
	// that draws it, the commands and the phone after the shell they use.
	at := func(name string) int { return strings.Index(page, `<script src="/js/`+name+`"></script>`) }

	if !(at("states.js") < at("answer.js") && at("answer.js") < at("console.js")) || at("answer.js") < 0 {
		t.Error("answer.js must load after states.js and before console.js")
	}

	if !(at("shell.js") < at("palette.js") && at("shell.js") < at("phone.js")) || at("palette.js") < 0 || at("phone.js") < 0 {
		t.Error("palette.js and phone.js must load after shell.js")
	}

	// The commands: a dialog that starts hidden, straight under the body
	// (a dialog inside the shell would be made inert with it), under the
	// program's own warnings.
	if !regexp.MustCompile(`<div class="palette" id="palette" role="dialog" aria-modal="true" aria-labelledby="palette-title" hidden>`).MatchString(page) {
		t.Error("the commands are not a hidden dialog with a name")
	}

	if d := depthAt(t, page, `id="palette"`); d != 0 {
		t.Errorf("the commands are %d levels inside the page, not straight under the body", d)
	}

	if d := depthAt(t, page, `id="palette-open"`); d == 0 {
		t.Error("depthAt finds nothing inside anything; the check above proves nothing")
	}

	if !regexp.MustCompile(`(?s)\n\.palette \{[^}]*z-index: 8900;`).MatchString(css) {
		t.Error("the commands are not under the warnings (z-index 8900 under 9000)")
	}

	for _, rule := range []string{
		"[data-theme] .palette[hidden] { display: none; }", "[data-theme] .answer-said[hidden] { display: none; }",
		"[data-theme] .tab-count[hidden] { display: none; }", "[data-theme] .palette-none[hidden] { display: none; }",
		"[data-theme] .shell.menu-open .nav .nav-item .nav-count-said[hidden] { display: none; }",
		// Without these the question before disconnecting would stand
		// open beside the button that asks it, and the block would show
		// in the computer's own window.
		"    [data-theme] .shell.menu-open .menu-device[hidden],\n    [data-theme] .shell.menu-open .menu-device-note[hidden],\n" +
			"    [data-theme] .menu-device-off[hidden],\n    [data-theme] .menu-device-ask[hidden] { display: none; }",
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("console.css has no %q: what is hidden would still be drawn", rule)
		}
	}

	if !regexp.MustCompile(`id="palette-open"[^>]*aria-haspopup="dialog"[^>]*data-i18n-label="cmdk.open"><span class="palette-open-word" data-i18n="cmdk.openWord">[^<]+</span> <kbd>Ctrl\+K</kbd>`).MatchString(strings.Join(strings.Fields(page), " ")) {
		t.Error("the conversation's head has no button to the commands")
	}

	// Room in the head: the name of what is on screen is not squeezed to
	// nothing by the button, what is wrong may be cut short, and while it
	// speaks on a window that is not very wide the word beside Ctrl+K and
	// the line saying where it works make room; narrower, no button.
	// The name's room is a wide window's rule only: on a phone the head is
	// a grid whose middle is narrower than that, and the name wraps there.
	// And the widths repeat for the two larger sizes of the text, where
	// the same window holds fewer of the page's pixels.
	for _, rule := range []string{
		"@media (min-width: 761px) {\n    [data-theme] .topbar .head-title { min-width: 136px; }\n",
		"    [data-theme] .topbar .net-line { flex: 0 1 auto; min-width: 0; }\n    [data-theme] .topbar .net-line #net-text { min-width: 0; overflow: hidden; text-overflow: ellipsis; }\n}",
		"[data-theme] .topbar .pill-status { flex: 0 1 auto; min-width: 0; }",
		"@media (max-width: 1295px) { [data-theme] .topbar .palette-open { display: none; } }",
		"@media (max-width: 1375px) { [data-theme] .topbar .palette-open-word { display: none; } }",
		"@media (min-width: 761px) and (max-width: 1407px) {\n    [data-theme] .topbar:has(#conn-dot:not(.online)) .palette-open { display: none; }",
		"@media (min-width: 761px) and (max-width: 1727px) {\n    [data-theme] .topbar:has(#conn-dot:not(.online)) .net-line,\n    [data-theme] .topbar:has(#conn-dot:not(.online)) .palette-open-word { display: none; }",
		"@media (max-width: 1423px) { :root[data-text=\"large\"] .topbar .palette-open { display: none; } }",
		"@media (max-width: 1507px) { :root[data-text=\"large\"] .topbar .palette-open-word { display: none; } }",
		"@media (min-width: 761px) and (max-width: 1547px) {\n    :root[data-text=\"large\"] .topbar:has(#conn-dot:not(.online)) .palette-open { display: none; }",
		"@media (min-width: 761px) and (max-width: 1895px) {\n    :root[data-text=\"large\"] .topbar:has(#conn-dot:not(.online)) .net-line,",
		"@media (max-width: 1551px) { :root[data-text=\"larger\"] .topbar .palette-open { display: none; } }",
		"@media (max-width: 1647px) { :root[data-text=\"larger\"] .topbar .palette-open-word { display: none; } }",
		"@media (min-width: 761px) and (max-width: 1687px) {\n    :root[data-text=\"larger\"] .topbar:has(#conn-dot:not(.online)) .palette-open { display: none; }",
		"@media (min-width: 761px) and (max-width: 2079px) {\n    :root[data-text=\"larger\"] .topbar:has(#conn-dot:not(.online)) .net-line,",
		// The commands fit the window at the larger sizes of the text too.
		"padding: calc(12vh / var(--z, 1)) 16px 16px;",
		"max-height: min(560px, calc(76vh / var(--z, 1)));",
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("console.css has no %q", rule)
		}
	}

	// On a phone the three under an answer are icons of 44 px.
	phone := strings.Join(phoneRules(t, css), "\n")

	if !regexp.MustCompile(`\.answer-act \{ width: 44px;`).MatchString(phone) || !strings.Contains(phone, ".answer-act-word { display: none; }") {
		t.Error("on a phone the answer's buttons are not icons of 44 px")
	}

	if !regexp.MustCompile(`(?s)\n\.answer-act \{[^}]*min-height: 44px;[^}]*min-width: 44px;`).MatchString(css) {
		t.Error("an answer's button can be smaller than 44 px")
	}

	// The tabs: an icon drawn here over each name, a count on Day and Memory.
	bar := between(t, page, `<nav class="tabbar phone-only"`, `</nav>`)

	tabs := regexp.MustCompile(`(?s)<button type="button" class="tab-item" data-view="([a-z]+)">(.*?)</button>`).FindAllStringSubmatch(bar, -1)
	if len(tabs) != 4 {
		t.Fatalf("the phone has %d tabs, not four", len(tabs))
	}

	for _, tab := range tabs {
		if !strings.Contains(tab[2], `<svg class="tab-icon"`) || !strings.Contains(tab[2], `aria-hidden="true"`) {
			t.Errorf("the %s tab has no icon", tab[1])
		}

		if !regexp.MustCompile(`<span data-i18n="nav2\.[a-z0-9]+">`).MatchString(tab[2]) {
			t.Errorf("the %s tab has no name", tab[1])
		}

		counted := tab[1] == "day" || tab[1] == "memory"
		if strings.Contains(tab[2], `<span class="tab-count" hidden></span>`) != counted {
			t.Errorf("the %s tab: a count is expected on Day and Memory only", tab[1])
		}
	}

	if strings.Contains(bar, "<img") || strings.Contains(bar, "<use") {
		t.Error("a tab's icon comes from a file; they are drawn in the page")
	}

	// The menu: a count in words beside five sections, and the block of a
	// connected device, hidden until a device is known to be asking.
	for _, view := range []string{"day", "memory", "mail", "code", "routines"} {
		entry := regexp.MustCompile(`(?s)<button type="button" class="nav-item[^"]*" data-view="` + view + `"[^>]*>.*?</button>`).FindString(page)
		if !strings.Contains(entry, `<span class="nav-count-said" data-count="`+view+`" hidden></span>`) {
			t.Errorf("the menu's %s entry has no place for its count", view)
		}
	}

	if !regexp.MustCompile(`<section class="menu-device" id="menu-device" aria-labelledby="menu-device-label" hidden>`).MatchString(page) {
		t.Error("the block of a connected device does not start hidden")
	}

	if !regexp.MustCompile(`id="menu-device-ask" hidden`).MatchString(page) || !regexp.MustCompile(`id="menu-device-note"[^>]*hidden`).MatchString(page) {
		t.Error("the question before disconnecting, or the note under the block, does not start hidden")
	}

	// On a wide window none of the phone's pieces is drawn.
	if !strings.Contains(css, "\n.nav-count-said, .menu-device, .menu-device-note { display: none; }") {
		t.Error("the menu's counts in words and the device's block are drawn on a wide window too")
	}
}

// depthAt is how many open containers the first tag holding marker is
// inside of, counted over the body with comments left out.
func depthAt(t *testing.T, page, marker string) int {
	t.Helper()

	body := page[strings.Index(page, "<body>")+len("<body>"):]
	body = regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(body, "")

	at := strings.Index(body, marker)
	if at < 0 {
		t.Fatalf("the page has no %s", marker)
	}

	at = strings.LastIndex(body[:at], "<")
	depth := 0

	for _, tag := range regexp.MustCompile(`</?(?:div|section|nav|aside|header|footer|main|form|article|details|ul|ol|table)\b`).FindAllString(body[:at], -1) {
		if strings.HasPrefix(tag, "</") {
			depth--
		} else {
			depth++
		}
	}

	return depth
}

func between(t *testing.T, s, from, to string) string {
	t.Helper()

	a := strings.Index(s, from)
	if a < 0 {
		t.Fatalf("no %q", from)
	}

	b := strings.Index(s[a:], to)
	if b < 0 {
		t.Fatalf("no %q after %q", to, from)
	}

	return s[a : a+b]
}

// phoneRules are the bodies of every "@media (max-width: 760px)" block of
// the stylesheet, in the order they stand.
func phoneRules(t *testing.T, css string) []string {
	t.Helper()

	const head = "@media (max-width: 760px) {"

	var out []string

	for rest := css; ; {
		at := strings.Index(rest, head)
		if at < 0 {
			break
		}

		rest = rest[at+len(head):]
		depth, end := 1, -1

		for i := 0; i < len(rest) && end < 0; i++ {
			switch rest[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					end = i
				}
			}
		}

		if end < 0 {
			t.Fatal("a phone block of the stylesheet does not end")
		}

		out = append(out, rest[:end])
		rest = rest[end:]
	}

	if len(out) < 5 {
		t.Fatalf("found only %d phone blocks; the scan is broken", len(out))
	}

	return out
}

/*
 * The phone's head (seen on dev on 11.12.2026): where it works ("May use an
 * online model") and what is wrong ("online · the model is not answering")
 * were given the same place in the head's grid at 760 px and less, and were
 * drawn one over the other. Each has a row of its own, named in the head's
 * rows, and no rule left in the stylesheet puts them in one place again.
 */
func TestThePhoneHeadKeepsItsTwoLinesApart(t *testing.T) {
	blocks := phoneRules(t, readAsset(t, filepath.Join("css", "console.css")))

	area := func(selector string) []string {
		var got []string

		re := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(selector) + ` \{([^}]*)\}`)

		for _, block := range blocks {
			for _, m := range re.FindAllStringSubmatch(block, -1) {
				if a := regexp.MustCompile(`grid-area:\s*([a-z]+)`).FindStringSubmatch(m[1]); a != nil {
					got = append(got, a[1])
				}
			}
		}

		return got
	}

	net, pill := area("[data-theme] .topbar .net-line"), area("[data-theme] .topbar .pill")

	if len(net) == 0 || len(pill) == 0 {
		t.Fatalf("the phone's head places neither line: net %v, pill %v", net, pill)
	}

	for _, n := range net {
		for _, p := range pill {
			if n == p {
				t.Errorf("where it works and what is wrong share the place %q in the phone's head: one is drawn over the other", n)
			}
		}
	}

	// Both places are rows of the head, one under the other.
	var rows string

	for _, block := range blocks {
		if m := regexp.MustCompile(`(?s)\[data-theme\] \.topbar \{.*?grid-template-areas:(.*?);`).FindStringSubmatch(block); m != nil {
			rows = m[1]
		}
	}

	lines := regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(rows, -1)

	rowOf := func(name string) int {
		for i, l := range lines {
			if strings.Fields(l[1])[0] == name {
				return i
			}
		}

		return -1
	}

	n, p := rowOf(net[len(net)-1]), rowOf(pill[len(pill)-1])
	if n < 0 || p < 0 || n == p {
		t.Errorf("the phone's head has no row each for the two lines (rows %q, net in %d, pill in %d)", rows, n, p)
	}
}

/*
 * The speak route says when the program took the words and said nothing
 * (PN_SCRIPTS_ASSISTANT_SILENT, every test): "Read aloud" under an answer
 * then says why nothing is heard, where it used to look as if it had read.
 */
func TestTheSpeakRouteSaysWhenTheProgramIsSilent(t *testing.T) {
	if speech.Available() == nil {
		t.Skip("nothing installed here can speak: the route refuses before it is silent")
	}

	ts, _, _ := newServer(t)

	code, body := call(t, "POST", ts.URL+"/api/speak", `{"text":"hello","wait":true}`)
	if code != http.StatusOK {
		t.Fatalf("speak answered %d: %s", code, body)
	}

	var got struct {
		Speaking bool  `json:"speaking"`
		Silent   *bool `json:"silent"`
	}

	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}

	if got.Silent == nil || !*got.Silent {
		t.Errorf("a silent program did not say it is silent: %s", body)
	}
}

// stepDOM is what the step's scripts need beyond the shared stand-in
// document: presses, removing and replacing, a document that finds by id.
const stepDOM = fakeDOM + `
const fs = require('fs');
const path = require('path');
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
Object.defineProperty(El.prototype, 'id', { get() { return this.attrs.id || ''; }, set(v) { this.attrs.id = String(v); } });
El.prototype.click = function () { if (!this.disabled) { let e = this; const ev = { target: this }; while (e) { fire(e, 'click', ev); e = e.parentNode; } fire(document, 'click', ev); } };
El.prototype.remove = function () { const p = this.parentNode; if (p) p.children = p.children.filter((c) => c !== this); this.parentNode = null; };
El.prototype.replaceWith = function (other) { const p = this.parentNode; if (!p) return; other.parentNode = p; p.children = p.children.map((c) => (c === this ? other : c)); this.parentNode = null; };
El.prototype.select = function () { this.selected = true; };
Object.defineProperty(El.prototype, 'isConnected', { get() { for (let e = this; e; e = e.parentNode) if (e === html) return true; return false; }, set() {} });
Object.defineProperty(El.prototype, 'offsetParent', { get() { for (let e = this; e; e = e.parentNode) if (e.hidden || e.gone) return null; return this.parentNode; } });
const body = h('body');
const html = h('html', { lang: 'en' }, body);
const document = {
    documentElement: html, body,
    getElementById: (id) => html.all().find((e) => e.id === id) || null,
    querySelector: (s) => html.querySelector(s),
    querySelectorAll: (s) => html.querySelectorAll(s),
    createElement: (t) => h(t),
    createElementNS: (ns, t) => h(t, { xmlns: ns }),
    addEventListener(type, fn) { on(document, type, fn); },
    get activeElement() { return focused; },
};
const winListeners = {};
class CustomEvent { constructor(type, init) { this.type = type; this.detail = init && init.detail; } }
const window = {
    pnT: (k, v) => k + (v ? JSON.stringify(v) : ''),
    pnEnglish: (k) => 'en:' + k,
    navigator: {},
    matchMedia,
    addEventListener(type, fn) { (winListeners[type] = winListeners[type] || []).push(fn); },
    dispatchEvent(e) { for (const fn of winListeners[e.type] || []) fn(e); },
};
const load = (name) => new Function('window', 'document', 'CustomEvent', 'fetch', fs.readFileSync(path.join(process.argv[2], name), 'utf8'))(window, document, CustomEvent, (...a) => fetch_(...a));
let fetch_ = async () => { throw new Error('no fetch'); };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 8; i++) await tick(); };
const out = {};
`

func runStep(t *testing.T, script string) map[string]json.RawMessage {
	t.Helper()

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	for _, name := range []string{"answer.js", "palette.js", "phone.js", "profiles.js", "upkeep.js"} {
		src, err := assets.ReadFile("assets/js/" + name)
		if err != nil {
			t.Fatal(err)
		}

		os.WriteFile(filepath.Join(dir, name), src, 0o644)
	}

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(stepDOM+`
(async () => {
`+script+`
console.log(JSON.stringify(out));
})().catch((e) => { console.log(JSON.stringify({ error: String(e && e.stack || e) })); });
`), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}

	if e, ok := got["error"]; ok {
		t.Fatalf("the page script failed: %s", e)
	}

	return got
}

// want compares what the page script reported under each name.
func want(t *testing.T, got map[string]json.RawMessage, expect map[string]string) {
	t.Helper()

	for name, value := range expect {
		if string(got[name]) != value {
			t.Errorf("%s = %s, want %s", name, got[name], value)
		}
	}
}

/*
 * The row under an answer: four buttons, each with its word and its name
 * for a screen reader; copying by the browser's way, by the older way where
 * there is none, and saying so when neither works; asking the same again
 * through the box's own send, and saying so when a turn is running; no
 * Repeat where no question is known; reading aloud through the program's
 * voice, a second press stopping it; a report to the maker that opens in
 * the mail program; and every case in which nothing is
 * heard said in the line under the buttons, never in silence.
 */
func TestTheAnswerActionsCopyRepeatAndReadAloud(t *testing.T) {
	got := runStep(t, `
load('answer.js');
const A = window.pnAnswer;
const posts = [];
let speakAnswer = { speaking: true, silent: false };
let speakFails = null;
let release = null;
let can = true;
let here = true;
let busy = false;
const asked = [];
const make = (question) => A.actions({
    text: 'You owe 4 860,00 EUR [1].', question,
    ask: (q) => { if (busy) return false; asked.push(q); return true; },
    post: (p, b) => { posts.push(p + ' ' + JSON.stringify(b)); if (p !== '/api/speak') return Promise.resolve({ stopped: true });
        return new Promise((ok, no) => { release = () => (speakFails ? no(new Error(speakFails)) : ok(speakAnswer)); }); },
    canSpeak: () => can, here: () => here,
});
const row = make('How much do we owe?');
body.appendChild(row);
const btn = (r, act) => r.querySelectorAll('button').find((b) => b.dataset.act === act);
const said = (r) => { const p = r.querySelector('.answer-said'); return p.hidden ? '' : p.textContent; };
out.acts = row.querySelectorAll('button').map((b) => b.dataset.act);
out.labels = row.querySelectorAll('button').map((b) => b.getAttribute('aria-label') + '|' + b.dataset.i18nLabel + '|' + b.querySelector('.answer-act-word').dataset.i18n + '|' + b.querySelector('.answer-act-word').textContent);
out.icons = row.querySelectorAll('button').every((b) => b.querySelectorAll('svg').length === 1 && b.querySelector('svg').getAttribute('aria-hidden') === 'true');
out.group = row.querySelector('.answer-acts').getAttribute('role') + '|' + row.querySelector('.answer-acts').getAttribute('aria-label');
out.saidStartsHidden = row.querySelector('.answer-said').hidden && row.querySelector('.answer-said').getAttribute('role') === 'status';

// Copy: the browser's way.
const copied = [];
window.navigator.clipboard = { writeText: async (s) => { copied.push(s); } };
btn(row, 'copy').click(); await settle();
out.copied = copied;
out.copiedSaid = said(row);
// Refused there: the older way, through a field that is taken away again.
window.navigator.clipboard = { writeText: async () => { throw new Error('denied'); } };
let exec = 0; let fieldValue = '';
document.execCommand = (c) => { exec++; const f = body.querySelector('textarea'); fieldValue = f && f.selected ? f.value : ''; return c === 'copy'; };
btn(row, 'copy').click(); await settle();
out.olderWay = exec + '|' + fieldValue + '|' + said(row) + '|' + body.querySelectorAll('textarea').length;
// Neither: said, not silent.
document.execCommand = () => false;
btn(row, 'copy').click(); await settle();
out.copyFailed = said(row);
delete window.navigator.clipboard;
delete document.execCommand;
btn(row, 'copy').click(); await settle();
out.copyNoWay = said(row);

// Repeat: the same question; refused while a turn runs.
btn(row, 'repeat').click();
out.asked = asked.slice();
out.askedSaid = said(row);
busy = true;
btn(row, 'repeat').click();
out.busyAsked = asked.length;
out.busySaid = said(row);
busy = false;
// No question known: no Repeat.
out.noQuestion = make('').querySelectorAll('button').map((b) => b.dataset.act);

// Read aloud: asked with wait, the button becomes Stop while it reads.
btn(row, 'read').click(); await settle();
out.readPost = posts.slice();
out.whileReading = btn(row, 'read').getAttribute('aria-label') + '|' + btn(row, 'read').classList.contains('is-reading') + '|' + said(row);
btn(row, 'read').click(); await settle();
out.secondPress = posts[posts.length - 1];
release(); await settle();
out.afterReading = btn(row, 'read').getAttribute('aria-label') + '|' + btn(row, 'read').classList.contains('is-reading') + '|' + said(row) + '|' + btn(row, 'read').querySelectorAll('svg').length;
// A program started silent says so.
speakAnswer = { speaking: true, silent: true };
btn(row, 'read').click(); await settle(); release(); await settle();
out.silent = said(row);
// A page that is not on the computer says where it is read.
here = false; speakAnswer = { speaking: true };
btn(row, 'read').click(); await settle();
out.elsewhere = said(row);
release(); await settle();
here = true;
// The program refuses: its reason is said.
speakFails = 'the sound device is busy';
btn(row, 'read').click(); await settle(); release(); await settle();
out.failed = said(row) + '|' + btn(row, 'read').classList.contains('is-reading');
speakFails = null;
// Nothing here can speak: said, and the program is not asked.
can = false;
const before = posts.length;
btn(row, 'read').click(); await settle();
out.noVoice = said(row) + '|' + (posts.length - before);
// Not known yet: tried.
can = undefined;
btn(row, 'read').click(); await settle();
out.unknownTried = posts.length - before;
release(); await settle();

// A report opens the message here; away from the computer the address is said.
btn(row, 'report').click(); await settle();
out.reported = posts[posts.length - 1] + '|' + said(row);
here = false;
const reports = posts.length;
btn(row, 'report').click(); await settle();
out.reportedAway = (posts.length - reports) + '|' + said(row);
here = true;

// The line is said again in the page's language.
can = false;
btn(row, 'read').click(); await settle();
window.pnT = (k) => 'bg:' + k;
window.dispatchEvent({ type: 'pn-language' });
out.saidAgain = said(row);
`)

	want(t, got, map[string]string{
		"acts":         `["copy","repeat","read","report"]`,
		"reported":     `"/api/answers/report {\"text\":\"You owe 4 860,00 EUR [1].\"}|ans.reportOpen"`,
		"reportedAway": `"0|ans.reportWrite"`,
		"labels": `["ans.copy|ans.copy|ans.copy|ans.copy","ans.repeat|ans.repeat|ans.repeat|ans.repeat",` +
			`"ans.read|ans.read|ans.read|ans.read","ans.report|ans.report|ans.report|ans.report"]`,
		"icons":            `true`,
		"group":            `"group|ans.label"`,
		"saidStartsHidden": `true`,
		"copied":           `["You owe 4 860,00 EUR [1]."]`,
		"copiedSaid":       `"ans.copied"`,
		"olderWay":         `"1|You owe 4 860,00 EUR [1].|ans.copied|0"`,
		"copyFailed":       `"ans.copyFailed"`,
		"copyNoWay":        `"ans.copyFailed"`,
		"asked":            `["How much do we owe?"]`,
		"askedSaid":        `""`,
		"busyAsked":        `1`,
		"busySaid":         `"ans.busy"`,
		"noQuestion":       `["copy","read","report"]`,
		"readPost":         `["/api/speak {\"text\":\"You owe 4 860,00 EUR [1].\",\"wait\":true}"]`,
		"whileReading":     `"ans.stop|true|ans.reading"`,
		"secondPress":      `"/api/interrupt {}"`,
		"afterReading":     `"ans.read|false||1"`,
		"silent":           `"ans.silent"`,
		"elsewhere":        `"ans.readingThere"`,
		"failed":           `"ans.readFailed{\"why\":\"the sound device is busy\"}|false"`,
		"noVoice":          `"ans.noVoice|0"`,
		"unknownTried":     `1`,
		"saidAgain":        `"bg:ans.noVoice"`,
	})
}

/*
 * In console.js: a finished answer (typed, spoken, or shown again from a
 * kept conversation) gets the row with its question; a greeting, a note and
 * an error get none; asking again is refused while a turn runs and is the
 * box's own send otherwise; the program's voice is known from its status.
 */
func TestTheConversationPutsTheActionsUnderFinishedAnswers(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	src := readAsset(t, filepath.Join("js", "console.js"))

	for _, call := range []string{
		"        wrap.appendChild(answerActions(text, answered));",
		"            answered: choice ? '' : text,\n",
		"addMessage(state.brainName, reply.reply, { cssClass: 'brain', answered: choice ? '' : said });",
		"state.canSpeak = s.capabilities.includes('speech');",
		"sources = [], answered = null } = {}) {",
	} {
		if !strings.Contains(src, call) {
			t.Errorf("console.js no longer has %q", call)
		}
	}

	// A greeting and what the assistant says by itself are not answers.
	for _, line := range []string{
		"addMessage(state.brainName, greeting.text, { cssClass: 'brain' });",
		"addMessage('system', lessonSaid(result), { cssClass: 'brain' });",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("console.js no longer has %q (a line that is not an answer, and gets no row)", line)
		}
	}

	dir := t.TempDir()

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(`
const state = { busy: false, canSpeak: undefined };
const talking = { on: false };
const sent = [];
const send = (q) => { sent.push(q); };
const posts = [];
const api = { post: async (p, b) => { posts.push(p); return {}; } };
let location = { hostname: '127.0.0.1' };
let given = null;
const window = { pnAnswer: { actions: (o) => { given = o; return {}; } } };
`+consoleFunction(t, src, "function answerActions(")+`
answerActions('An answer.', 'A question?');
const out = {};
out.text = given.text + '|' + given.question;
out.asked = given.ask('A question?') + '|' + sent.join(',');
state.busy = true;
out.refused = given.ask('A question?') + '|' + sent.length;
out.canSpeak = [given.canSpeak() === undefined, (state.canSpeak = false, given.canSpeak()), (state.canSpeak = true, given.canSpeak())];
out.here = [given.here(), (location = { hostname: '192.168.1.20' }, given.here()), (location = { hostname: 'localhost' }, given.here())];
given.post('/api/speak', { text: 'x' });
out.posts = posts;
// Not while conversation mode is on, and not while its last answer is still
// being given after the microphone was switched off.
out.mayRead = [given.mayRead(), (talking.on = true, given.mayRead()), (talking.on = false, talking.running = true, given.mayRead()), (talking.running = false, given.mayRead())];
console.log(JSON.stringify(out));
`), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}

	want(t, got, map[string]string{
		"text":     `"An answer.|A question?"`,
		"asked":    `"true|A question?"`,
		"refused":  `"false|1"`,
		"canSpeak": `[true,false,true]`,
		"here":     `[true,false,true]`,
		"posts":    `["/api/speak"]`,
		"mayRead":  `["","ans.talkOn","ans.talkOn",""]`,
	})
}

// paletteDOM is the page as the commands need it: the column with two
// sections and one under More, the dialog, the head's button, a warning of
// the program's own, something that was inert before, and a script.
const paletteDOM = `
const item = (view, key) => h('button', { class: 'nav-item', 'data-view': view }, h('span', { 'data-i18n': key }));
const clicks = [];
const navItems = [item('console', 'nav2.console'), item('memory', 'nav2.memory'), item('models', 'nav2.settings'), item('privacy', 'nav.privacy')];
for (const n of navItems) n.addEventListener('click', () => clicks.push(n.dataset.view));
const search = h('input', { id: 'conv-search' });
const shellEl = h('div', { class: 'shell' }, h('nav', { id: 'nav' }, ...navItems, search),
    h('button', { id: 'palette-open', 'aria-expanded': 'false' }), h('h1', { id: 'view-title' }), h('textarea', { id: 'input' }),
    h('button', { 'data-language-choice': 'bg' }), h('button', { 'data-language-choice': 'en' }));
const warning = h('div', { class: 'drive-lost' });
const first = h('div', { id: 'first-profiles' });
first.inert = true;
const tag = h('script');
const pal = h('div', { id: 'palette', hidden: '' }, h('div', { class: 'palette-box' },
    h('input', { id: 'palette-input' }), h('ul', { id: 'palette-list' }), h('p', { id: 'palette-none', hidden: '' })));
for (const c of [warning, shellEl, first, pal, tag]) body.appendChild(c);
const input = document.getElementById('palette-input');
input.value = '';
const type = (text) => { input.value = text; fire(input, 'input', {}); };
const key = (k, more) => fire(document, 'keydown', Object.assign({ key: k }, more || {}));
const names = () => document.getElementById('palette-list').children.map((r) => r.dataset.cmd);
const chosenNow = () => document.getElementById('palette-list').children.filter((r) => r.getAttribute('aria-selected') === 'true').map((r) => r.dataset.cmd);
let theme = 'system'; const themes = [];
window.pnTheme = { get: () => theme, set: (c) => { theme = c; themes.push(c); return true; } };
let lang = 'en';
window.pnLang = () => lang;
const langs = [];
for (const b of shellEl.querySelectorAll('button').filter((b) => b.dataset.languageChoice)) b.addEventListener('click', () => { lang = b.dataset.languageChoice; langs.push(lang); });
const shown = []; let fresh = 0; let menus = 0; let menuClosed = 0;
window.pnShow = (v) => shown.push(v);
window.brainCommands = { newConversation: () => { fresh++; } };
window.pnShell = { openMenu: () => { menus++; }, closeMenu: () => { menuClosed++; } };
load('palette.js');
const P = window.pnPalette;
`

/*
 * The commands: Ctrl+K and Cmd+K open them, the button too; the list has
 * every section of the navigation once, a new conversation, the search,
 * the themes and the language not in use now, and the way to private mode;
 * typing narrows it, in the page's language or by the English word; the
 * arrows go round, Enter does what is chosen, Esc closes and gives the
 * focus back; everything behind is out of reach while it is open and as it
 * was afterwards; it does not open over a dialog that must be answered.
 */
func TestTheCommandsListFilterAndRun(t *testing.T) {
	got := runStep(t, paletteDOM+`
const opener = document.getElementById('palette-open');
opener.focus();
out.startsClosed = pal.hidden && !P.isOpen();
const ev = key('k', { ctrlKey: true });
out.opened = !pal.hidden && ev.defaultPrevented && focused === input && opener.getAttribute('aria-expanded') === 'true';
out.names = names();
out.first = chosenNow();
out.inert = [warning.inert, shellEl.inert, first.inert, pal.inert, tag.inert];
out.rows = document.getElementById('palette-list').children.slice(0, 1).map((r) => r.getAttribute('role') + '|' + r.id + '|' + r.querySelectorAll('span').map((s) => s.textContent).join('/'));
out.active = input.getAttribute('aria-activedescendant');
out.menuClosed = menuClosed;

// Typing narrows it: by the page's word, by the English, by two parts.
type('nav2.sett');
out.bySection = names();
type('EN:NAV2.MEM');
out.byEnglish = names();
type('look dark');
out.byTwo = names();
type('zzz');
out.none = names().length + '|' + document.getElementById('palette-none').hidden + '|' + input.getAttribute('aria-activedescendant');
key('Enter');
out.enterOnNothing = P.isOpen();
type('');
out.noneGone = document.getElementById('palette-none').hidden;

// The arrows go round.
key('ArrowUp');
out.up = chosenNow();
key('ArrowDown'); key('ArrowDown');
out.down = chosenNow();
out.tab = key('Tab').defaultPrevented;

// Enter does it: the section's own entry is pressed, the dialog is gone,
// what was behind is as it was, the focus is on what was gone to.
key('Enter');
out.ran = clicks.slice();
out.closed = pal.hidden + '|' + opener.getAttribute('aria-expanded');
out.inertAfter = [warning.inert, shellEl.inert, first.inert, tag.inert];
out.focusAfterGo = focused === document.getElementById('view-title');

// Esc closes and the focus goes back where it was; so does a second Ctrl+K.
search.focus();
key('k', { metaKey: true });
out.cmdK = P.isOpen();
const esc = key('Escape');
out.esc = !P.isOpen() && esc.defaultPrevented && esc.stopped === true && focused === search;
key('K', { ctrlKey: true }); key('k', { ctrlKey: true });
out.toggled = !P.isOpen() && focused === search;
out.otherKeys = [key('k').defaultPrevented, key('k', { ctrlKey: true, shiftKey: true }).defaultPrevented, key('Escape').defaultPrevented, P.isOpen()];

// The button opens it; a press on a row does it.
opener.click();
type('cc.newConversation');
document.getElementById('palette-list').children[0].click();
out.newConversation = fresh + '|' + shown.join(',') + '|' + (focused === document.getElementById('input')) + '|' + P.isOpen();

// The search of the conversations: the box, on the menu screen on a phone.
P.open(); type('nav2.searchLabel'); key('Enter');
out.search = (focused === search) + '|' + menus;
shellEl.gone = true;
P.open(); type('nav2.searchLabel'); key('Enter');
out.searchOnPhone = (focused === search) + '|' + menus;
shellEl.gone = false;

// The theme: the two not in use; done, and the focus back where it was.
opener.focus();
P.open(); type('look.dark'); key('Enter');
out.theme = themes.join(',') + '|' + (focused === opener);
P.open();
out.themesOffered = names().filter((n) => n.startsWith('theme-'));
// The language: the other one, by the page's own button.
out.langOffered = names().filter((n) => n.startsWith('lang-'));
type('cmdk.lang.bg'); key('Enter');
out.lang = langs.join(',');
P.open();
out.langOfferedAfter = names().filter((n) => n.startsWith('lang-'));
// Private mode leads to Settings; nothing is switched from here.
type('cmdk.private'); key('Enter');
out.private = clicks[clicks.length - 1];

// A dialog that must be answered first: the commands wait.
body.classList.add('first-profiles-open');
key('k', { ctrlKey: true });
out.waits = P.isOpen();
body.classList.remove('first-profiles-open');
const boot = h('div', { id: 'boot-screen', class: 'boot-screen' });
body.appendChild(boot);
out.waitsForStart = P.open();
boot.classList.add('done');
out.afterStart = P.open();
out.bootReachable = boot.inert;
`)

	want(t, got, map[string]string{
		"startsClosed": `true`,
		"opened":       `true`,
		"names": `["go-console","go-memory","go-models","go-privacy","new","search","theme-light","theme-dark",` +
			`"lang-bg","private"]`,
		"first":            `["go-console"]`,
		"inert":            `[false,true,true,false,false]`,
		"rows":             `["option|palette-opt-go-console|cmdk.kind.go/nav2.console"]`,
		"active":           `"palette-opt-go-console"`,
		"menuClosed":       `1`,
		"bySection":        `["go-models"]`,
		"byEnglish":        `["go-memory"]`,
		"byTwo":            `["theme-dark"]`,
		"none":             `"0|false|null"`,
		"enterOnNothing":   `true`,
		"noneGone":         `true`,
		"up":               `["private"]`,
		"down":             `["go-memory"]`,
		"tab":              `true`,
		"ran":              `["memory"]`,
		"closed":           `"true|false"`,
		"inertAfter":       `[false,false,true,false]`,
		"focusAfterGo":     `true`,
		"cmdK":             `true`,
		"esc":              `true`,
		"toggled":          `true`,
		"otherKeys":        `[false,false,false,false]`,
		"newConversation":  `"1|console|true|false"`,
		"search":           `"true|0"`,
		"searchOnPhone":    `"true|1"`,
		"theme":            `"dark|true"`,
		"themesOffered":    `["theme-light","theme-system"]`,
		"langOffered":      `["lang-bg"]`,
		"lang":             `"bg"`,
		"langOfferedAfter": `["lang-en"]`,
		"private":          `"models"`,
		"waits":            `false`,
		"waitsForStart":    `false`,
		"afterStart":       `true`,
		"bootReachable":    `false`,
	})
}

/*
 * Nothing in the commands gives the page a power it did not have: the
 * script posts nothing and reads nothing from the program, and private mode
 * is not switched from it.
 */
func TestTheCommandsAskTheProgramNothing(t *testing.T) {
	src := readAsset(t, filepath.Join("js", "palette.js"))
	code := regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`).ReplaceAllString(src, "")

	for _, gone := range []string{"fetch(", "XMLHttpRequest", "sendBeacon", "/api/", "pnDesk", "api.post", "api.get"} {
		if strings.Contains(code, gone) {
			t.Errorf("palette.js has %q: a command does only what a press elsewhere on the page does", gone)
		}
	}
}

// phoneDOM is the page as the phone's pieces need it: two tabs with a
// count, the menu's entries with a place for words, the device's block.
const phoneDOM = `
const tabOf = (view, key, counted) => h('button', { class: 'tab-item', 'data-view': view }, h('span', { 'data-i18n': key }), ...(counted ? [h('span', { class: 'tab-count', hidden: '' })] : []));
const tabs = h('nav', { class: 'tabbar' }, tabOf('console', 'nav2.console'), tabOf('day', 'nav2.day1', true), tabOf('memory', 'nav2.memory', true));
const entry = (view) => h('button', { class: 'nav-item', 'data-view': view }, h('span', { class: 'nav-count-said', 'data-count': view, hidden: '' }));
const menu = h('nav', { id: 'nav' }, ...['day', 'memory', 'mail', 'code', 'routines'].map(entry),
    h('section', { id: 'menu-device', hidden: '' }, h('strong', { id: 'menu-device-name' }), h('span', { id: 'menu-device-where' }),
        h('button', { id: 'menu-device-off' }), h('div', { id: 'menu-device-ask', hidden: '' }, h('button', { id: 'menu-device-yes' }), h('button', { id: 'menu-device-no' })),
        h('p', { id: 'menu-device-said', hidden: '' })),
    h('p', { id: 'menu-device-note', hidden: '' }));
const opener = h('button', { id: 'menu-open' });
for (const c of [opener, menu, tabs]) body.appendChild(c);
const count = (view, n) => window.pnCount(view, n);
const saidOf = (view) => { const s = menu.querySelector('.nav-count-said[data-count="' + view + '"]'); return s.hidden ? '' : s.textContent; };
const badge = (view) => { const b = tabs.querySelector('.tab-item[data-view="' + view + '"]').querySelector('.tab-count'); return b.hidden ? '' : b.textContent; };
const label = (view) => tabs.querySelector('.tab-item[data-view="' + view + '"]').getAttribute('aria-label');
const reads = { day: 0, routines: 0, code: 0 };
let dayDone = null;
const quiet = [];
window.pnDay = { load: (refresh, q) => { reads.day++; out.dayRefresh = refresh; quiet.push(q); return new Promise((ok) => { dayDone = ok; }); } };
window.pnRoutines = { load: async (q) => { reads.routines++; quiet.push(q); } };
window.pnCode = { load: async (q) => { reads.code++; quiet.push(q); } };
const asked = [];
let prefs = { me: null, phone: { reach: 'network', outside: false } };
let deleteStatus = 200;
let reloads = 0;
window.location = { reload: () => { reloads++; } };
const signals = [];
global.AbortSignal = function () {};
global.AbortSignal.timeout = (ms) => 'limit:' + ms;
fetch_ = async (url, init) => {
    asked.push(((init && init.method) || 'GET') + ' ' + url);
    if (url === '/api/preferences') signals.push(init && init.signal);
    if (url === '/api/preferences') return { ok: true, json: async () => prefs };
    if (url === '/api/paired/me') return { ok: deleteStatus === 200, status: deleteStatus, json: async () => ({}) };
    throw new Error('unexpected ' + url);
};
`

/*
 * The counts: told by the screens' own scripts, drawn as a number on the
 * tab (with the words as the tab's name for a screen reader) and in words on
 * the menu screen, one and many said differently, nothing drawn for nothing.
 * The screens that count are read by their own scripts on a narrow window
 * only: once the program answers, when the menu is opened, after an answer
 * and a decision, one read at a time.
 */
func TestThePhoneCountsWhatTheScreensCount(t *testing.T) {
	got := runStep(t, phoneDOM+`
// The drafts were counted before this script ran (maildesk.js reads them
// as it loads): that count is taken up.
window.pnMailDrafts = 2;
load('phone.js');
out.countedBefore = saidOf('mail');
out.nothingYet = [saidOf('day'), badge('day'), badge('memory'), label('day')];
count('day', 4); count('memory', 1); count('mail', 3); count('code', 1); count('routines', 2);
out.words = ['day', 'memory', 'mail', 'code', 'routines'].map(saidOf);
out.badges = [badge('day'), badge('memory')];
out.labels = [label('day'), label('memory'), label('console')];
count('mail', 1); count('memory', 2);
out.oneAndMany = [saidOf('mail'), saidOf('memory'), badge('memory')];
count('memory', 0); count('day', 250); count('code', -1); count('routines', 'x'); count('nowhere', 5);
out.edges = [saidOf('memory'), badge('memory'), label('memory'), badge('day'), saidOf('code'), saidOf('routines')];
out.kept = window.pnPhone.counts();

// The page's language changes: the words are said again.
window.pnT = (k, v) => 'bg:' + k + (v ? JSON.stringify(v) : '');
window.dispatchEvent({ type: 'pn-language' });
out.again = [saidOf('day'), label('day')];

// Reading: the first status, the menu, an answer, a decision; one at a time.
out.beforeStatus = reads.day;
window.dispatchEvent({ type: 'pn-status', detail: { name: 'Assistant' } });
await settle();
out.atStart = [reads.day, reads.routines, reads.code, out.dayRefresh];
// Each such read is a quiet one: what it cannot read is not said on a
// screen nobody opened.
out.quiet = quiet.slice();
window.dispatchEvent({ type: 'pn-status', detail: { name: 'Assistant' } });
window.dispatchEvent({ type: 'pn-answered' });
window.dispatchEvent({ type: 'pn-decided' });
opener.click();
await settle();
out.whileReading = reads.day;
dayDone(); await settle();
out.onceMore = reads.day;
dayDone(); await settle();
out.settled = [reads.day, reads.routines, reads.code];
window.dispatchEvent({ type: 'pn-answered' }); await settle(); dayDone(); await settle();
out.afterAnswer = reads.day;
`)

	want(t, got, map[string]string{
		"countedBefore": `"phone.n.drafts{\"n\":2}"`,
		"nothingYet":    `["","","",null]`,
		"words": `["phone.n.today{\"n\":4}","phone.n.waitsOne{\"n\":1}","phone.n.drafts{\"n\":3}","phone.n.waitsOne{\"n\":1}",` +
			`"phone.n.waitsMany{\"n\":2}"]`,
		"badges":       `["4","1"]`,
		"labels":       `["nav2.day1, phone.n.today{\"n\":4}","nav2.memory, phone.n.waitsOne{\"n\":1}",null]`,
		"oneAndMany":   `["phone.n.draft{\"n\":1}","phone.n.waitsMany{\"n\":2}","2"]`,
		"edges":        `["","",null,"99+","",""]`,
		"kept":         `{"mail":1,"day":250,"memory":0,"code":0,"routines":0}`,
		"again":        `["bg:phone.n.today{\"n\":250}","bg:nav2.day1, bg:phone.n.today{\"n\":250}"]`,
		"beforeStatus": `0`,
		"atStart":      `[1,1,0,false]`,
		"quiet":        `[true,true]`,
		"whileReading": `1`,
		"onceMore":     `2`,
		"settled":      `[2,2,0]`,
		"afterAnswer":  `3`,
	})

	// On a wide window nothing is read for the sake of a count; made
	// narrow afterwards, the screens are read then, and in the assistant's
	// own window the Code screen is among them.
	wide := runStep(t, strings.Replace(phoneDOM, "const tabOf",
		"let isNarrow = false;\nconst mm = { fns: [], get matches() { return isNarrow; }, addEventListener(t, f) { this.fns.push(f); } };\n"+
			"window.matchMedia = () => mm;\nwindow.pnDesk = { here: () => true };\nconst tabOf", 1)+`
load('phone.js');
window.dispatchEvent({ type: 'pn-status', detail: { name: 'Assistant' } });
window.dispatchEvent({ type: 'pn-answered' });
opener.click();
await settle();
out.reads = [reads.day, reads.routines, reads.code];
count('day', 3);
out.stillCounted = saidOf('day');
isNarrow = true;
for (const f of mm.fns) f({ matches: true });
await settle();
out.madeNarrow = [reads.day, reads.routines, reads.code, quiet];
isNarrow = false;
dayDone(); await settle();
for (const f of mm.fns) f({ matches: false });
await settle();
out.madeWide = reads.day;
// The assistant's own window is no device: nothing is asked about one.
out.askedAboutADevice = asked.length;
`)

	want(t, wide, map[string]string{
		"reads": `[0,0,0]`, "stillCounted": `"phone.n.today{\"n\":3}"`, "madeNarrow": `[1,1,1,[true,true,true]]`, "madeWide": `1`,
		"askedAboutADevice": `0`,
	})
}

/*
 * "This phone": not shown in the computer's own window (nobody is told to
 * be a device there), shown on a connected device with its name, what it is
 * connected to and where it works; disconnecting asks first, is the same
 * request as on the Settings screen, shows the locked page afterwards, and
 * says so when it did not happen.
 */
func TestThePhoneMenuShowsThisPhoneOnAConnectedDeviceOnly(t *testing.T) {
	got := runStep(t, phoneDOM+`
load('phone.js');
const block = document.getElementById('menu-device');
const note = document.getElementById('menu-device-note');
const text = (id) => document.getElementById(id).textContent;
window.dispatchEvent({ type: 'pn-status', detail: { name: 'Work' } });
dayDone && dayDone();
// A connected device.
prefs = { me: { id: 'AB12', name: 'Pixel 8', full: false }, phone: { reach: 'network', outside: false } };
// Yes before any question was shown does nothing.
document.getElementById('menu-device-yes').click(); await settle();
out.unasked = asked.filter((a) => a.startsWith('DELETE')).length;
opener.click(); await settle();
out.device = [block.hidden, note.hidden, text('menu-device-name'), text('menu-device-where')];
out.buttons = [document.getElementById('menu-device-off').hidden, document.getElementById('menu-device-ask').hidden];
prefs.phone.outside = true; opener.click(); await settle();
out.outside = text('menu-device-where');
prefs.phone = { reach: 'here' }; prefs.me.name = ''; opener.click(); await settle();
out.here = [text('menu-device-name'), text('menu-device-where')];

// Asked first; Cancel leaves everything as it was.
document.getElementById('menu-device-off').click();
out.asking = [document.getElementById('menu-device-off').hidden, document.getElementById('menu-device-ask').hidden, focused === document.getElementById('menu-device-no')];
out.nothingSentYet = asked.filter((a) => a.startsWith('DELETE')).length;
document.getElementById('menu-device-no').click();
out.cancelled = [document.getElementById('menu-device-off').hidden, document.getElementById('menu-device-ask').hidden, asked.filter((a) => a.startsWith('DELETE')).length];

// Yes: the device takes itself away, and the page is read again.
document.getElementById('menu-device-off').click();
deleteStatus = 500;
document.getElementById('menu-device-yes').click(); await settle();
const said = document.getElementById('menu-device-said');
out.failed = [said.hidden, said.textContent, reloads];
deleteStatus = 200;
document.getElementById('menu-device-yes').click(); await settle();
out.left = [asked.filter((a) => a === 'DELETE /api/paired/me').length, reloads, said.hidden];

// Taken away at the computer meanwhile (the program no longer knows the
// device): the page is read again all the same, it is the locked one now.
document.getElementById('menu-device-off').click();
deleteStatus = 401;
document.getElementById('menu-device-yes').click(); await settle();
out.alreadyGone = [reloads, said.hidden];
out.limit = signals.every((s) => s === 'limit:15000') && signals.length > 0;

// The menu opened again starts without the question.
document.getElementById('menu-device-off').click();
opener.click(); await settle();
out.reopened = [document.getElementById('menu-device-off').hidden, document.getElementById('menu-device-ask').hidden];

// No longer a device (the program stopped naming it): the block goes,
// and the page does not ask again who it is.
prefs = { me: null, phone: { reach: 'here' } };
opener.click(); await settle();
out.gone = [block.hidden, note.hidden];
const before = asked.length;
opener.click(); await settle(); opener.click(); await settle();
out.notAskedAgain = asked.length - before;
`)

	// A browser at the computer, not the assistant's window: asked once who
	// it is, the program names no device, and it is not asked again.
	browser := runStep(t, phoneDOM+`
load('phone.js');
const block = document.getElementById('menu-device');
window.dispatchEvent({ type: 'pn-status', detail: { name: 'Work' } });
dayDone && dayDone();
opener.click(); await settle(); opener.click(); await settle(); opener.click(); await settle();
out.browser = [block.hidden, document.getElementById('menu-device-note').hidden, asked.filter((a) => a.includes('preferences')).length];
`)

	want(t, browser, map[string]string{"browser": `[true,true,1]`})

	want(t, got, map[string]string{
		"unasked":        `0`,
		"device":         `[false,false,"phone.with{\"device\":\"Pixel 8\",\"name\":\"Work\"}","phone.whereNetwork"]`,
		"buttons":        `[false,true]`,
		"outside":        `"phone.whereOutside"`,
		"here":           `["phone.with{\"device\":\"prefs.unnamed\",\"name\":\"Work\"}","phone.whereHere"]`,
		"asking":         `[true,false,true]`,
		"nothingSentYet": `0`,
		"cancelled":      `[false,true,0]`,
		"failed":         `[false,"phone.offFailed",0]`,
		"left":           `[2,1,true]`,
		"reopened":       `[false,true]`,
		"gone":           `[true,true]`,
		"alreadyGone":    `[2,true]`,
		"limit":          `true`,
		"notAskedAgain":  `0`,
	})
}

/*
 * Each screen that counts tells the phone after its own read, and the
 * lessons waiting come from the status the page already reads: phone.js
 * asks the program for no count of its own.
 */
func TestTheScreensTellThePhoneTheirCounts(t *testing.T) {
	for name, line := range map[string]string{
		"day.js":       "if (window.pnCount) window.pnCount('day', ahead(visible(last.today || []), at(last.now) || new Date()).length);",
		"routines.js":  "if (window.pnCount) window.pnCount('routines', (last.runs || []).filter((r) => r.state === 'waiting').length);",
		"code.js":      "if (window.pnCount) window.pnCount('code', last.run && last.run.pending ? 1 : 0);",
		"maildesk.js":  "window.pnMailDrafts = n;\n        if (window.pnCount) window.pnCount('mail', n);",
		"dashboard.js": "if (window.pnCount) window.pnCount('memory', lessonsWaiting);",
	} {
		if !strings.Contains(readAsset(t, filepath.Join("js", name)), line) {
			t.Errorf("%s no longer tells the phone its count (%s)", name, line)
		}
	}

	phone := regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`).ReplaceAllString(readAsset(t, filepath.Join("js", "phone.js")), "")

	if strings.Contains(phone, "setInterval") || strings.Contains(phone, "setTimeout") {
		t.Error("phone.js reads on a timer: a count is told by the screen that read it")
	}

	for _, m := range regexp.MustCompile(`'(/api/[a-z/]+)'`).FindAllStringSubmatch(phone, -1) {
		if m[1] != "/api/preferences" && m[1] != "/api/paired/me" {
			t.Errorf("phone.js asks the program for %s", m[1])
		}
	}
}
