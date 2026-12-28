package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * The Business page (2.0.0; assets/js/business.js, its words in
 * business-words.js, its styles in css/business.css, all three asked for
 * when the page is first opened).
 */

// businessWords reads the page's words: every key with its English and
// its Bulgarian.
func businessWords(t *testing.T) map[string][2]string {
	t.Helper()

	src := readAsset(t, filepath.Join("js", "business-words.js"))
	entry := regexp.MustCompile(`'([\w.]+)':\s*\[\s*'((?:[^'\\]|\\.)*)',\s*'((?:[^'\\]|\\.)*)',?\s*\]`)
	out := map[string][2]string{}

	for _, m := range entry.FindAllStringSubmatch(src, -1) {
		if _, twice := out[m[1]]; twice {
			t.Errorf("%s is written twice", m[1])
		}

		out[m[1]] = [2]string{strings.ReplaceAll(m[2], `\'`, `'`), strings.ReplaceAll(m[3], `\'`, `'`)}
	}

	if named := strings.Count(src, "': ["); named != len(out) || len(out) < 300 {
		t.Fatalf("%d keys are written and %d were read; has the shape of the file changed?", named, len(out))
	}

	return out
}

// Every fixed reason a route of the office can give is said by the page
// in English and in Bulgarian, under the page's prefix for its kind.
func TestEveryReasonOfTheOfficeIsSaidInBothLanguages(t *testing.T) {
	words := businessWords(t)
	cyrillic := regexp.MustCompile(`[а-яА-Я]`)
	latinWord := regexp.MustCompile(`[A-Za-z]{4,}`)

	prefix := map[string]string{
		"why": "biz.why.", "licence_why": "biz.lic.", "licence_states": "biz.ls.",
		"states": "biz.st.", "reach": "biz.reach.", "request_states": "biz.rs.",
	}

	reasons := BusinessReasons()
	said := 0

	for field, list := range reasons {
		pre, known := prefix[field]
		if !known {
			t.Errorf("the page has no words for the reasons called %q", field)

			continue
		}

		for _, key := range list {
			w, has := words[pre+key]
			if !has {
				t.Errorf("%s is not said: %s%s is missing", key, pre, key)

				continue
			}

			said++

			if strings.TrimSpace(w[0]) == "" || cyrillic.MatchString(w[0]) {
				t.Errorf("%s%s in English: %q", pre, key, w[0])
			}

			// Bulgarian, with no English word left in it but the names
			// of things (PN Scripts, Business, PNSB1, .md, MB).
			bg := w[1]
			for _, name := range []string{"PN Scripts", "Business", "PNSB1", ".md", "MB", "{name}", "{rule_text}", "{rule_texts}", "{note}", "{doc_mb}", "{skill_mb}"} {
				bg = strings.ReplaceAll(bg, name, "")
			}

			if !cyrillic.MatchString(bg) || latinWord.MatchString(bg) {
				t.Errorf("%s%s in Bulgarian: %q", pre, key, w[1])
			}
		}
	}

	if said < 90 {
		t.Errorf("only %d reasons were held to the page's words", said)
	}

	// A reason about the office being on hold says what to do: it is the
	// whole of what somebody reads when their office stops.
	for _, key := range reasons["why"] {
		if !strings.HasPrefix(key, "held.") {
			continue
		}

		for i, lang := range []string{"English", "Bulgarian"} {
			if s := words["biz.why."+key][i]; !strings.HasSuffix(s, ".") || len([]rune(s)) < 30 {
				t.Errorf("%s in %s is not a sentence: %q", key, lang, s)
			}
		}
	}

	// And nothing is said for a reason the program does not have.
	have := map[string]bool{}
	for field, list := range reasons {
		for _, key := range list {
			have[prefix[field]+key] = true
		}
	}

	// A request the program stopped in the middle of is the page's own state.
	have["biz.rs.stopped"] = true

	for key := range words {
		for _, pre := range prefix {
			if strings.HasPrefix(key, pre) && !have[key] && !strings.HasPrefix(key, "biz.lic.b.") {
				t.Errorf("%s is said, and the program has no such reason", key)
			}
		}
	}
}

// What the page chooses from is named in both languages: the six actions
// with their one line, the roles, who approves, the kinds of a log line,
// the kinds in the library.
func TestWhatTheOfficePageChoosesFromIsNamed(t *testing.T) {
	words := businessWords(t)

	var want []string

	for _, a := range office.Actions() {
		want = append(want, "biz.act."+a, "biz.act."+a+".what")
	}

	for _, r := range []office.Role{office.Admin, office.Approver, office.Member} {
		want = append(want, "biz.role."+string(r))
	}

	for _, w := range []string{office.WhoAdmin, office.WhoApprovers} {
		want = append(want, "biz.who."+w)
	}

	for _, k := range audit.Kinds() {
		want = append(want, "biz.ak."+string(k))
	}

	want = append(want, "biz.kind.document", "biz.kind.skill", "biz.who.none")

	for _, key := range want {
		if w, has := words[key]; !has || w[0] == "" || w[1] == "" {
			t.Errorf("%s is not named in both languages", key)
		}
	}

	if len(office.Actions()) != 6 {
		t.Errorf("the page has a row for six actions, and the program has %d", len(office.Actions()))
	}

	// The groups of tools are called what More tools calls them.
	i18n := readAsset(t, filepath.Join("js", "i18n.js"))

	for _, g := range tools.Extras() {
		if !strings.Contains(i18n, "'extras.g."+g.ID+".name': [") {
			t.Errorf("the group %s has no name the Business page can use", g.ID)
		}
	}
}

// The page's words: two languages each, no dashes, no price, no key.
func TestTheOfficePagesWordsAreFitToRead(t *testing.T) {
	words := businessWords(t)
	cyrillic := regexp.MustCompile(`[а-яА-Я]`)
	russian := regexp.MustCompile(`[ыэёЫЭЁ]`)
	sameInBoth := map[string]bool{"biz.count": true}

	for key, w := range words {
		for _, s := range w {
			if strings.ContainsAny(s, "–—") {
				t.Errorf("%s has a dash: %q", key, s)
			}

			for _, price := range []string{"€", "$", "лв", "EUR", "BGN", " per seat", "на място на месец"} {
				if strings.Contains(s, price) {
					t.Errorf("%s names a price (%q): %q", key, price, s)
				}
			}
		}

		if cyrillic.MatchString(w[0]) {
			t.Errorf("%s has Bulgarian in its English: %q", key, w[0])
		}

		if !cyrillic.MatchString(w[1]) && !sameInBoth[key] {
			t.Errorf("%s has no Bulgarian: %q", key, w[1])
		}

		if russian.MatchString(w[1]) {
			t.Errorf("%s has a letter Bulgarian does not use: %q", key, w[1])
		}

		// The same things filled in, in both languages.
		vars := regexp.MustCompile(`\{\w+\}`)
		en, bg := vars.FindAllString(w[0], -1), vars.FindAllString(w[1], -1)

		if key != "biz.appr.names" && strings.Join(sorted(en), " ") != strings.Join(sorted(bg), " ") {
			t.Errorf("%s fills in %v in English and %v in Bulgarian", key, en, bg)
		}
	}

	// Where a key comes from is said once, with no price.
	if from := words["biz.keyFrom"]; from[0] != "A key comes from PN Scripts: office@pnscripts.com" || !strings.Contains(from[1], "office@pnscripts.com") {
		t.Errorf("where a key comes from: %q", from)
	}

	// The notice somebody reads before joining says what the log holds
	// and what it never holds.
	on := words["biz.notice.auditOn"]
	if !strings.Contains(on[0], "keeps a log of what your assistant does") || !strings.Contains(on[0], "Never what you say, and never its answers") ||
		!strings.Contains(on[1], "Никога какво казвате и никога неговите отговори") {
		t.Errorf("the notice before joining: %q", on)
	}

	// And what it does hold for the approvers: the card of an action that
	// needs an approval, with whatever text that card carries.
	for _, key := range []string{"biz.notice.requests", "biz.appr.lead"} {
		said := words[key]

		if !strings.Contains(said[0], "what its card says is written to the office folder for the approvers. That can include the text to be sent.") ||
			!strings.Contains(said[1], "написаното на картата му се записва в папката на офиса за одобрителите. То може да включва и текста, който ще се изпрати.") {
			t.Errorf("%s does not say what an approval writes into the folder: %q", key, said)
		}
	}
}

func sorted(list []string) []string {
	out := append([]string{}, list...)

	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}

	return out
}

// The page is in the menu and has its section; its script, words and
// styles are not asked for until it is opened, and then all three are.
func TestTheOfficePageIsAskedForWhenItIsOpened(t *testing.T) {
	page := readAsset(t, "index.html")
	shell := readAsset(t, filepath.Join("js", "shell.js"))

	for _, want := range []string{
		`<button type="button" class="nav-item" data-view="business">`,
		`<span data-i18n="nav.business">Business</span>`,
		`<section class="view view-business" data-view="business" hidden>`,
		`id="biz-lead"`, `id="biz-body"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("index.html does not have %s", want)
		}
	}

	for _, file := range []string{"/js/business.js", "/js/business-words.js", "/css/business.css"} {
		if strings.Contains(page, file) {
			t.Errorf("index.html asks for %s before the page is opened", file)
		}

		if !strings.Contains(shell, "'"+file+"'") {
			t.Errorf("shell.js never asks for %s", file)
		}

		if _, err := assets.ReadFile("assets" + file); err != nil {
			t.Errorf("%s is not compiled in: %v", file, err)
		}
	}

	// The talk bar does not sit over the page, as on the other pages of
	// settings; and what is hidden is not drawn.
	css := readAsset(t, filepath.Join("css", "console.css"))
	if !strings.Contains(css, `[data-theme] .shell[data-view="business"] .talkbar { display: none; }`) {
		t.Error("the talk bar is not taken off the Business page")
	}

	own := readAsset(t, filepath.Join("css", "business.css"))
	if !strings.Contains(own, ".biz [hidden]") || !strings.Contains(own, "display: none") {
		t.Error("business.css does not keep what is hidden from being drawn")
	}

	for _, moving := range []string{"animation", "transition", "@keyframes"} {
		if strings.Contains(own, moving) {
			t.Errorf("business.css moves something by itself (%s)", moving)
		}
	}

	// Drawn as text only, and the server's English is never the only
	// thing said.
	script := readAsset(t, filepath.Join("js", "business.js"))
	for _, never := range []string{"innerHTML", "insertAdjacentHTML", "outerHTML", "document.write", "out.error", "body.error", "b.error"} {
		if strings.Contains(script, never) {
			t.Errorf("business.js uses %s", never)
		}
	}
}

// The page in node: which screen each state is, what is said across the
// top, days and sizes in each language, and the walk from no office to an
// office without the key ever being drawn.
func TestTheOfficePageDrawsEachStateAndNeverTheKey(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	for _, name := range []string{"business.js", "business-words.js"} {
		os.WriteFile(filepath.Join(dir, name), []byte(readAsset(t, filepath.Join("js", name))), 0o644)
	}

	reasons, _ := json.Marshal(BusinessReasons())

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const dir = process.argv[2];
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
Object.defineProperty(El.prototype, 'id', { get() { return this.attrs.id || ''; }, set(v) { this.attrs.id = String(v); } });
El.prototype.replaceChildren = function (...kids) { this.children = []; this.text = ''; for (const k of kids) this.appendChild(k); };
El.prototype.removeChild = function (c) { this.children = this.children.filter((x) => x !== c); c.parentNode = null; return c; };
El.prototype.contains = function (c) { return c === this || this.all().includes(c); };
El.prototype.click = function () { if (!this.disabled) fire(this, 'click', { target: this }); };
const lead = h('p', { id: 'biz-lead' });
const bizBody = h('div', { id: 'biz-body' });
const view = h('section', { class: 'view view-business' }, lead, bizBody);
const rail = h('span', { id: 'nav-business', class: 'nav-count' });
rail.hidden = true;
const body = h('body', {}, view, rail);
const railNow = () => (rail.hidden ? 'hidden' : String(rail.textContent));
const document = { body, hidden: false, activeElement: null, documentElement: h('html'),
    getElementById: (id) => body.all().find((e) => e.id === id) || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s),
    createElement: (t) => h(t), addEventListener() {}, removeEventListener() {} };
let lang = 'en';
const W = {};
let inWindow = true;
const window = { pnCountOffice: (n) => { rail.textContent = String(n); rail.hidden = !(n > 0); }, pnAddWords: (m) => Object.assign(W, m),
    pnT: (k, v) => { let s = W[k] ? W[k][lang === 'bg' ? 1 : 0] : k; for (const [a, b] of Object.entries(v || {})) s = s.split('{' + a + '}').join(b); return s; },
    pnLang: () => lang, pnToolName: (t) => 'tool ' + t,
    pnDesk: { here: () => inWindow, read: (p, init) => init, refused: (status, b) => status === 403 && !!b && b.desk === 'not the window' },
    addEventListener() {}, dispatchEvent() {} };
W['desk.notHere'] = ['Not the window.', 'Не е прозорецът.'];
W['office.or'] = [' or ', ' или '];
W['office.nobody'] = ['somebody', 'някой'];
W['extras.g.browser.name'] = ['A browser signed in as you', 'Браузър с вашите профили'];
new Function('window', fs.readFileSync(path.join(dir, 'business-words.js'), 'utf8'))(window);

const KEY = 'PNSB1.eyJzZWNyZXQiOiJuZXZlci1kcmF3biJ9.c2lnbmF0dXJlLW9mLXRoZS1rZXk';
const licence = { id: 'B-2026-0007', company: 'Example Office Ltd', seats: 5, from: '2026-01-01', until: '2026-12-31', test: true, end: 'a2V5', status: { state: 'active', works: true } };
const none = { state: 'none', applies: false, reach: 'reachable', rules: { text: [], groups_off: [], private_only: false, audit: false }, approvals: [], roster: [] };
const rules = { text: [{ id: 'r1', text: 'Name the date in every offer.' }], groups_off: ['browser'], private_only: true, audit: true };
const inOffice = (state, role) => ({ state, applies: true, folder: '/srv/office', reach: 'reachable', office: 'Example Office', fingerprint: 'ABCD-EFGH-IJKL-MNOP',
    licence: JSON.parse(JSON.stringify(licence)), seats: 2, seats_of: 5, my_name: 'Vera', my_seat: 's1',
    me: { seat: 's1', name: 'Vera', role, publishes: true, added: '2026-12-01T09:00:00Z' },
    roster: [{ seat: 's1', name: 'Vera', role, publishes: true, added: '2026-12-01T09:00:00Z', me: true }, { seat: 's2', name: 'Pat', role: 'member', publishes: false, added: '2026-12-02T09:00:00Z' }],
    rules, approvals: [{ id: 'a1', action: 'send', who: 'approvers', note: 'Ask before mail to a client.' }], version: 4,
    changed: '2026-12-19T10:00:00Z', checked: '2026-12-19T10:05:00Z', waiting_lines: 0, waiting_requests: 0 });
let office = none;
let smallView = { state: 'none', applies: false };
let requests = { for_me: [], mine: [], ended: [] };
const posted = [];
let answer = null;
const options = { actions: ['send', 'post', 'commit', 'files', 'purchase', 'delete'], roles: ['admin', 'approver', 'member'], who: ['admin', 'approvers'],
    groups: ['browser'], kinds: ['document', 'skill'], limits: { name: 80, rule_text: 1000, rule_texts: 50, note: 300, decision_note: 500, document_bytes: 52428800, skill_bytes: 1048576 },
    reasons: `+string(reasons)+` };
const reply = (status, b) => ({ ok: status < 400, status, json: async () => b });
const asked = [];
const fetch = async (url, init) => {
    if (init && init.method === 'POST') {
        const sent = JSON.parse(init.body || '{}');
        posted.push([url, sent]);
        if (answer) { const a = answer; answer = null; return reply(a[0], a[1]); }
        if (url === '/api/business/start') { office = inOffice('admin', 'admin'); office.office = sent.name; return reply(200, { office }); }
        if (url === '/api/business/look') return reply(200, { seen: { folder: sent.folder, office: 'Example Office', company: 'Example Office Ltd', seats: 2, seats_of: 5,
            fingerprint: 'ABCD-EFGH-IJKL-MNOP', audit: true, rules: rules.text, groups_off: ['browser'], private_only: true, approvals: [{ id: 'a1', action: 'send', who: 'approvers' }], ok: true } });
        if (url === '/api/business/join') { office = Object.assign(inOffice('waiting', 'member'), { me: null, my_name: sent.my_name }); return reply(200, { office }); }
        if (url === '/api/business/licence/check') return reply(200, { licence: { id: 'B-2027-0001', company: 'Example Office Ltd', seats: 9, from: '2027-01-01', until: '2027-12-31', status: sent.key === 'OVER' ? { state: 'ended', works: false, why: 'ended' } : { state: 'active', works: true } } });
        return reply(200, { office });
    }
    asked.push(url);
    if (url === '/api/business') return reply(200, smallView);
    if (url === '/api/business/office') return inWindow ? reply(200, { office, options }) : reply(403, { desk: 'not the window' });
    if (url === '/api/business/library') return reply(200, { items: [{ id: 'e1', kind: 'document', name: 'prices.pdf', size: 1572864, by: 's2', by_name: 'Pat', at: '2026-12-10T08:30:00Z', may_remove: true }],
        refused: [{ file: 'x.json', name: 'odd.pdf', by: 's9', why: 'entry.signature' }], may_publish: true });
    if (url === '/api/business/requests') return reply(200, requests);
    if (url === '/api/business/joiners') return reply(200, { joiners: [{ seat: 's3', name: 'Zed', asked: '2026-12-18T12:00:00Z', key: 'QRST-UVWX' }], refused: [] });
    if (url.startsWith('/api/business/audit')) return reply(200, { logs: [{ seat: 's1', name: 'Vera', former: false, last: '2026-12-03T09:00:00Z', result: { intact: true, lines: 3 },
        lines: [{ n: 1, at: '2026-12-01T09:00:00Z', seat: 's1', kind: 'office', what: 'started', outcome: 'done', summary: 'Started the office Example Office' },
            { n: 2, at: '2026-12-02T09:00:00Z', seat: 's1', kind: 'tool', what: 'send_mail', outcome: 'waiting', summary: 'Sends a mail in your name.' },
            { n: 3, at: '2026-12-03T09:00:00Z', seat: 's1', kind: 'tool', what: '(a skill)', outcome: 'done', summary: 'A skill.' }] },
        { seat: 's8', name: 'Old', former: true, result: { intact: false, lines: 7, broken_at: 4, why: 'audit.missing' }, lines: [] }],
        said_bg: { 'A skill.': 'Умение.', 'Sends a mail in your name.': 'Изпраща писмо от ваше име.' } });
    return reply(404, {});
};
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 12; i++) await tick(); };
const text = () => bizBody.textContent;
const everything = () => body.textContent + ' ' + body.all().map((e) => String(e.value === undefined ? '' : e.value)).join(' ');
const buttons = () => bizBody.querySelectorAll('button').map((b) => b.textContent).filter(Boolean);
const press = async (label) => { const b = body.querySelectorAll('button').find((x) => x.textContent === label); if (!b) throw new Error('no button ' + label + ' among ' + buttons().join(' | ')); b.click(); await settle(); };
const type = (id, value) => { const f = document.getElementById(id); if (!f) throw new Error('no field ' + id); f.value = value; fire(f, 'input'); };
const banner = () => bizBody.querySelectorAll('.biz-banner').map((b) => b.dataset.banner);
(async () => {
    new Function('window', 'document', 'fetch', 'setInterval', fs.readFileSync(path.join(dir, 'business.js'), 'utf8'))(window, document, fetch, () => 1);
    const B = window.pnBusiness;
    const out = {};
    await settle();

    // Which screen each state is.
    out.screens = ['none', 'waiting', 'member', 'admin', 'removed', 'damaged', 'new-and-unknown'].map((s) => B.screenOf({ state: s }, true));
    out.elsewhere = B.screenOf({ state: 'admin' }, false);

    // Days and sizes in each language.
    out.en = { day: B.day('2026-12-31'), size: [B.size(900), B.size(1536), B.size(1572864), B.size(52428800)], time: B.dayTime('2026-12-31T00:00:00').slice(0, 17) };
    lang = 'bg';
    out.bg = { day: B.day('2026-12-31'), size: [B.size(900), B.size(1536), B.size(1572864), B.size(52428800)], time: B.dayTime('2026-12-31T00:00:00').slice(0, 20) };
    const ending = Object.assign(inOffice('admin', 'admin'), {});
    ending.licence.status = { state: 'ending', works: true, days_left: 12 };
    out.bgEnding = B.banners(ending).map((b) => b.text);
    ending.licence.status = { state: 'grace', works: true, days_left: 1 };
    out.bgGrace = B.banners(ending).map((b) => b.text);
    out.bgWhy = [B.refusal(409, { why: 'licence.bad', licence_why: 'bad_signature', error: 'english' }), B.refusal(409, { why: 'seats.full', error: 'english' }),
        B.refusal(409, { why: 'office.held', held: 'held.signature', error: 'english' }), B.refusal(409, { why: 'never.heard.of', error: 'english words' }),
        B.refusal(403, { desk: 'not the window' }), B.refusal(503, { why: 'folder.away' }), B.refusal(500, null)];
    lang = 'en';

    // In no office, in the window.
    out.none = { screen: bizBody.dataset.screen, buttons: buttons(), text: text(), lead: lead.textContent };

    // Starting: four fields, the key in a textarea.
    await press('Start an office');
    out.startFields = bizBody.querySelectorAll('.biz-input').map((f) => f.tagName + ' ' + f.id);
    await press('Start the office');
    out.startEmpty = document.getElementById('biz-said-start').textContent;
    out.postedEmpty = posted.length;
    type('biz-f-folder', ' /srv/office ');
    type('biz-f-office', 'Example Office');
    type('biz-f-me', 'Vera');
    type('biz-f-key', KEY + '\n');

    // A key that is none: the reason in words, the form still there.
    answer = [409, { error: 'the licence key is not one', why: 'licence.bad', licence_why: 'bad_shape', office: none }];
    await press('Start the office');
    out.badKey = { said: document.getElementById('biz-said-start').textContent, screen: bizBody.dataset.screen, kept: document.getElementById('biz-f-folder').value };

    await press('Start the office');
    out.started = { post: posted[posted.length - 1], screen: bizBody.dataset.screen, text: text(), keyDrawn: everything().includes(KEY) || everything().includes('never-drawn'),
        said: document.getElementById('biz-said-office').textContent, buttons: buttons() };

    // The administrator's computer: every part is there.
    out.adminCards = bizBody.querySelectorAll('.biz-card').map((c) => c.id);
    out.adminLog = bizBody.querySelectorAll('.biz-verdict').map((v) => v.textContent);
    out.adminLines = bizBody.querySelectorAll('.biz-line-top').map((l) => l.textContent);
    out.adminLineTexts = bizBody.querySelectorAll('.biz-line-text').map((l) => l.textContent);
    out.rail = { admin: railNow() };
    out.adminLibrary = document.getElementById('biz-library').textContent;
    out.adminWho = bizBody.querySelectorAll('select').filter((s) => s.id.startsWith('biz-f-who-')).map((s) => s.id + '=' + s.value);

    // A new key says what it is for before anything changes.
    await press('Enter a new key');
    type('biz-f-newkey', 'OVER');
    await press('Check the key');
    out.keyOver = { said: document.getElementById('biz-office').textContent,
        use: document.getElementById('biz-office').querySelectorAll('button').filter((b) => b.textContent === 'Use this key' && !b.disabled).length };
    await press('Cancel');
    await press('Enter a new key');
    type('biz-f-newkey', KEY);
    await press('Check the key');
    out.newKey = { said: document.getElementById('biz-office').textContent, posts: posted.slice(-1).map((p) => p[0]), used: posted.some((p) => p[0] === '/api/business/licence'),
        buttons: document.getElementById('biz-office').querySelectorAll('button').map((b) => b.textContent) };
    await press('Use this key');
    out.newKeyUsed = { post: posted[posted.length - 1][0], sameKey: posted[posted.length - 1][1].key === KEY, keyDrawn: everything().includes(KEY) };

    // Leaving asks first, in a dialog under the body, and closing the
    // office says it ends for everybody.
    await press('Close the office');
    const dialog = body.querySelector('.biz-dialog');
    out.close = { under: dialog.parentNode.parentNode === body, role: dialog.getAttribute('role'), modal: dialog.getAttribute('aria-modal'), text: dialog.textContent, posted: posted.some((p) => p[0] === '/api/business/leave') };
    await press('Cancel');
    out.closeCancelled = { gone: !body.querySelector('.biz-dialog'), posted: posted.some((p) => p[0] === '/api/business/leave') };

    // A member: read-only rules, what waits, the banners; in Bulgarian.
    lang = 'bg';
    office = inOffice('member', 'member');
    office.held = 'held.rolled_back';
    office.reach = 'away';
    office.waiting_lines = 3;
    office.waiting_requests = 1;
    office.licence.status = { state: 'grace', works: true, days_left: 9 };
    requests = { for_me: [], mine: [{ invocation: 7, request: 'q1', tool: 'send_mail', summary: 'Send the offer to the client', waits_for: 'Ann or Vera',
        waits: [{ action: 'send', who: ['Ann', 'Vera'], note: '' }], asked: '2026-12-19T09:00:00Z', until: '2026-12-26T09:00:00Z', written: false }],
        ended: [{ at: '2026-12-18T09:00:00Z', tool: 'send_mail', summary: 'Send the list', state: 'refused', done: false, by: 'Ann', note: 'Not <b>yet</b>.' },
            { at: '2026-12-17T09:00:00Z', tool: 'send_mail', summary: 'Send the plan', state: 'stopped', done: false, by: 'Ann' }] };
    B.shown();
    await settle();
    out.member = { screen: bizBody.dataset.screen, banners: banner(), cards: bizBody.querySelectorAll('.biz-card').map((c) => c.id), text: text(),
        switches: document.getElementById('biz-rules').querySelectorAll('.day-switch').length, selects: bizBody.querySelectorAll('select').map((s) => s.id),
        mine: document.getElementById('biz-mine').textContent, doubleStop: /г\.\./.test(text()) };
    out.memberLines = bizBody.querySelectorAll('.biz-line').map((l) => l.textContent);
    // Pat's own request waits for somebody else: nothing here waits for Pat.
    out.rail.member = railNow();
    await press('Напускане на офиса');
    out.leave = body.querySelector('.biz-dialog').textContent;
    await press('Отказ');

    // An approver is asked; the card's line is text.
    office = inOffice('member', 'approver');
    requests = { for_me: [{ id: 'q9', seat: 's2', name: 'Pat', actions: ['send'], tool: 'send_mail', summary: 'Send <img src=x> to all', asked: '2026-12-19T09:00:00Z', until: '2026-12-26T09:00:00Z', mine: ['send'], waits: ['send'] }], mine: [], ended: [] };
    lang = 'en';
    B.shown();
    await settle();
    out.rail.approver = railNow();
    out.approver = { cards: bizBody.querySelectorAll('.biz-card').map((c) => c.id), forMe: document.getElementById('biz-forme').textContent, markup: bizBody.querySelectorAll('img').length };
    type('biz-f-decide-q9', 'Go ahead.');
    requests = { for_me: [], mine: [], ended: [] };
    await press('Approve');
    out.decided = posted[posted.length - 1];
    out.rail.decided = railNow();

    // The list is what counts where it was read; the status's own count
    // while it was not.
    office.waiting_for_me = 6;
    requests = { failed: true };
    B.shown();
    await settle();
    out.rail.listUnread = railNow();
    requests = { for_me: [], mine: [], ended: [] };
    office.waiting_for_me = 0;
    B.shown();
    await settle();

    // Waiting, removed, a file that cannot be used.
    office = Object.assign(inOffice('waiting', 'member'), { me: null });
    B.shown();
    await settle();
    out.waiting = { screen: bizBody.dataset.screen, text: text(), buttons: buttons(), groups: bizBody.querySelectorAll('.biz-fp-group').map((g) => g.textContent) };
    office = Object.assign(inOffice('removed', 'member'), { me: null, applies: false });
    B.shown();
    await settle();
    out.removed = { screen: bizBody.dataset.screen, buttons: buttons() };
    office = { state: 'damaged', why: 'state.plain', applies: false, reach: 'reachable' };
    B.shown();
    await settle();
    out.damaged = { screen: bizBody.dataset.screen, text: text(), buttons: buttons() };

    // Joining: the look first, then Join with the fingerprint shown.
    office = none;
    B.shown();
    await settle();
    await press('Join an office');
    type('biz-f-folder', '/srv/office');
    type('biz-f-me', 'Pat');
    await press('Look at the office');
    out.look = { text: text(), groups: bizBody.querySelectorAll('.biz-fp-group').map((g) => g.textContent), joined: posted.some((p) => p[0] === '/api/business/join') };
    await press('Join');
    out.joined = { post: posted[posted.length - 1], screen: bizBody.dataset.screen };

    /*
     * After the review of 2.0.0: what the page says and does in the states
     * its fixes added.
     */
    out.review = { accept: B.acceptBody({ seat: 's3', name: 'Zed', key: 'QRST-UVWX' }, 'approver'), acceptPlain: B.acceptBody({ seat: 's3' }, '') };

    // The office's file deleted on a seat: the rules still apply, and the
    // ways on are to leave, or to leave and join again.
    lang = 'en';
    office = { state: 'damaged', why: 'state.missing', applies: true, reach: 'reachable', office: 'Example Office', folder: '/srv/office', my_name: 'Pat',
        fingerprint: 'ABCD-EFGH-IJKL-MNOP', rules: { text: [], groups_off: ['browser'], private_only: true, audit: true }, approvals: [{ id: 'a1', action: 'send', who: 'approvers' }] };
    B.shown();
    await settle();
    out.review.missing = { screen: bizBody.dataset.screen, text: text(), buttons: buttons() };
    lang = 'bg';
    B.shown();
    await settle();
    out.review.missingBG = { text: text(), buttons: buttons() };
    lang = 'en';
    B.shown();
    await settle();
    await press('Leave the office');
    out.review.leaveAsk = body.querySelector('.biz-dialog').textContent;
    await press('Cancel');
    await press('Leave and join again');
    out.review.rejoinAsk = body.querySelector('.biz-dialog').textContent;
    office = none;
    await press('Yes, leave and join again');
    out.review.rejoin = { left: posted[posted.length - 1], screen: bizBody.dataset.screen, folder: document.getElementById('biz-f-folder').value,
        me: document.getElementById('biz-f-me').value, said: document.getElementById('biz-said-join').textContent };
    await press('Look at the office');
    out.review.sameKey = text();
    await press('Cancel');
    await press('Cancel');

    // A request that was cut says so; one that was not says nothing.
    office = inOffice('member', 'approver');
    requests = { for_me: [{ id: 'q10', seat: 's2', name: 'Pat', actions: ['send'], tool: 'send_mail',
        summary: 'To: client@example.org. Subject: Our offer. Attached: prices.pdf | Dear client … (2500 more characters not shown)', cut: 2500, mark: ' … (2500 more characters not shown)',
        asked: '2026-12-19T09:00:00Z', until: '2026-12-26T09:00:00Z', mine: ['send'], waits: ['send'] }], mine: [], ended: [] };
    B.shown();
    await settle();
    out.review.cut = { card: document.getElementById('biz-forme').textContent, lines: bizBody.querySelectorAll('.biz-cut').map((c) => c.textContent),
        one: B.cutLine({ cut: 1, name: 'Pat' }), none: B.cutLine({ cut: 0, name: 'Pat' }) + B.cutLine({}) };
    lang = 'bg';
    out.review.cutBG = [B.cutLine({ cut: 2500, name: 'Pat' }), B.cutLine({ cut: 1, name: 'Pat' })];
    out.review.logCutBG = B.verdict({ result: { intact: false, lines: 4, why: 'audit.cut', cut_after: 4 } });
    lang = 'en';
    out.review.logCut = B.verdict({ result: { intact: false, lines: 4, why: 'audit.cut', cut_after: 4 } });
    requests = { for_me: [], mine: [], ended: [] };

    // Somebody else was accepted under this seat: said while waiting,
    // without the line about rules that keep applying.
    office = Object.assign(inOffice('waiting', 'member'), { me: null, held: 'held.seat_key' });
    B.shown();
    await settle();
    out.review.heldWaiting = bizBody.querySelectorAll('.biz-banner').map((b) => b.textContent);

    // A member whose office is over by this computer's clock may ask to
    // join again; the administrator's computer is not offered that.
    office = inOffice('member', 'member');
    office.held = 'held.ended';
    office.licence.status = { state: 'ended', works: false };
    B.shown();
    await settle();
    out.review.ended = { leave: document.getElementById('biz-leave').textContent, buttons: document.getElementById('biz-leave').querySelectorAll('button').map((b) => b.textContent) };
    office = inOffice('admin', 'admin');
    office.held = 'held.ended';
    office.licence.status = { state: 'ended', works: false };
    office.carrying = { name: 'catalogue.pdf', done: 12582912, of: 52428800 };
    B.shown();
    await settle();
    out.review.endedAdmin = document.getElementById('biz-leave').querySelectorAll('button').map((b) => b.textContent);
    out.review.carrying = bizBody.querySelectorAll('.biz-carrying').map((c) => c.textContent);
    out.review.last = bizBody.querySelectorAll('.biz-log-last').map((c) => c.textContent);

    // The second review, and what the pictures showed. A request's line
    // is said in the page's language where the words are the program's.
    lang = 'bg';
    out.pass2 = {
        lead: B.shownSummary({ summary: 'A tool of an integration. | Notes: send_message', lead: 'A tool of an integration.', lead_bg: 'Инструмент на интеграция.' }),
        cut: B.shownSummary({ summary: 'Sends a mail in your name. | To: x | Dear … (97 more characters not shown)', cut: 97, mark: ' … (97 more characters not shown)', lead: 'Sends a mail in your name.', lead_bg: 'Изпраща писмо от ваше име.' }),
        cut1: B.shownSummary({ summary: 'Dear … (1 more characters not shown)', cut: 1, mark: ' … (1 more characters not shown)' }),
        typed: B.shownSummary({ summary: 'To: x | (5 more characters not shown) and more', cut: 0 }),
        decision: B.whatOf({ kind: 'decision', what: 'approved' }),
    };
    lang = 'en';
    out.pass2.en = B.shownSummary({ summary: 'Sends a mail in your name. | Dear … (97 more characters not shown)', cut: 97, mark: ' … (97 more characters not shown)', lead: 'Sends a mail in your name.', lead_bg: 'x' });
    office = inOffice('admin', 'admin');
    office.held = '';
    B.shown();
    await settle();
    out.pass2.hint = bizBody.querySelectorAll('.biz-joiners-hint').map((c) => c.textContent);
    const noteField = document.getElementById('biz-f-note-send');
    out.pass2.note = noteField ? noteField.tagName.toLowerCase() + ' ' + noteField.value : 'none';
    out.pass2.people = bizBody.querySelectorAll('.biz-person').length;
    answer = [200, { saved: { lines: 2, name: 'office-log-2026-12-19.csv', path: '/home/alex/Documents/office-log-2026-12-19.csv', folder: '/home/alex/Documents', folder_shown: '~/Documents' } }];
    await press('Export CSV');
    out.pass2.saved = document.getElementById('biz-said-log').textContent;
    office.reach = 'away';
    office.away_why = 'folder.moved';
    out.pass2.moved = B.banners(office).map((b) => b.text);

    // A paired phone: the few lines, and nothing to press.
    inWindow = false;
    asked.length = 0;
    smallView = { state: 'member', applies: true, office: 'Example Office', held: '', reach: 'away', rules: ['Name the date in every offer.'], groups_off: ['browser'], private_only: true, audit: true, waiting_for_others: 2, waiting_for_me: 3 };
    lang = 'bg';
    B.shown();
    await settle();
    out.rail.phone = railNow();
    out.phone = { screen: bizBody.dataset.screen, text: text(), buttons: buttons(), fields: bizBody.querySelectorAll('.biz-input').length, asked: asked.slice() };

    // Who approved is named with the yes, not as whoever carried it out
    // (the page is in Bulgarian by now).
    out.endedWords = [{ state: 'approved', done: true, by: 'Ann' }, { state: 'approved', done: false, by: 'Ann' }, { state: 'refused', by: 'Ann' }, { state: 'expired' },
        { state: 'approved', done: false, unsure: true, by: 'Ann', tool: 'send_draft' }, { state: 'approved', done: false, unsure: true, tool: 'click' }]
        .map((e) => window.pnBusiness.endedWords(e));

    console.log(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	var got struct {
		Screens   []string `json:"screens"`
		Elsewhere string   `json:"elsewhere"`
		EN, BG    struct {
			Day  string   `json:"day"`
			Size []string `json:"size"`
			Time string   `json:"time"`
		}
		BGEnding []string `json:"bgEnding"`
		BGGrace  []string `json:"bgGrace"`
		BGWhy    []string `json:"bgWhy"`
		None     struct {
			Screen, Text, Lead string
			Buttons            []string
		}
		StartFields []string `json:"startFields"`
		StartEmpty  string   `json:"startEmpty"`
		PostedEmpty int      `json:"postedEmpty"`
		BadKey      struct{ Said, Screen, Kept string }
		Started     struct {
			Post     []json.RawMessage
			Screen   string
			Text     string
			KeyDrawn bool `json:"keyDrawn"`
			Said     string
			Buttons  []string
		}
		AdminCards  []string `json:"adminCards"`
		AdminLog    []string `json:"adminLog"`
		AdminLines  []string `json:"adminLines"`
		AdminTexts  []string `json:"adminLineTexts"`
		MemberLines []string `json:"memberLines"`
		Rail        struct {
			Admin, Member, Approver, Decided, ListUnread, Phone string
		}
		AdminLibrary string   `json:"adminLibrary"`
		AdminWho     []string `json:"adminWho"`
		NewKey       struct {
			Said    string
			Posts   []string
			Used    bool
			Buttons []string
		} `json:"newKey"`
		NewKeyUsed struct {
			Post     string
			SameKey  bool `json:"sameKey"`
			KeyDrawn bool `json:"keyDrawn"`
		} `json:"newKeyUsed"`
		EndedWords []string `json:"endedWords"`
		KeyOver    struct {
			Said string `json:"said"`
			Use  int    `json:"use"`
		} `json:"keyOver"`
		Close struct {
			Under  bool
			Role   string
			Modal  string
			Text   string
			Posted bool
		}
		CloseCancelled struct{ Gone, Posted bool } `json:"closeCancelled"`
		Member         struct {
			Screen     string
			Banners    []string
			Cards      []string
			Text       string
			Switches   int
			Selects    []string
			Mine       string
			DoubleStop bool `json:"doubleStop"`
		}
		Leave    string
		Approver struct {
			Cards  []string
			ForMe  string `json:"forMe"`
			Markup int
		}
		Decided []json.RawMessage
		Waiting struct {
			Screen, Text string
			Buttons      []string
			Groups       []string
		}
		Removed struct {
			Screen  string
			Buttons []string
		}
		Damaged struct {
			Screen, Text string
			Buttons      []string
		}
		Look struct {
			Text   string
			Groups []string
			Joined bool
		}
		Review struct {
			Accept      map[string]any `json:"accept"`
			AcceptPlain map[string]any `json:"acceptPlain"`
			Missing     struct {
				Screen, Text string
				Buttons      []string
			}
			MissingBG struct {
				Text    string
				Buttons []string
			} `json:"missingBG"`
			LeaveAsk  string `json:"leaveAsk"`
			RejoinAsk string `json:"rejoinAsk"`
			Rejoin    struct {
				Left                     []json.RawMessage
				Screen, Folder, Me, Said string
			}
			SameKey string `json:"sameKey"`
			Cut     struct {
				Card      string
				Lines     []string
				One, None string
			}
			CutBG  []string `json:"cutBG"`
			LogCut struct {
				Bad  bool
				Text string
			} `json:"logCut"`
			LogCutBG struct {
				Bad  bool
				Text string
			} `json:"logCutBG"`

			HeldWaiting []string `json:"heldWaiting"`
			Ended       struct {
				Leave   string
				Buttons []string
			}
			EndedAdmin []string `json:"endedAdmin"`
			Carrying   []string `json:"carrying"`
			Last       []string `json:"last"`
		}
		Joined struct {
			Post   []json.RawMessage
			Screen string
		}
		Pass2 struct {
			Lead, Cut, Cut1, Typed, Decision, En, Note, Saved string
			Hint, Moved                                       []string
			People                                            int
		}
		Phone struct {
			Screen, Text string
			Buttons      []string
			Fields       int
			Asked        []string
		}
	}

	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}

	has := func(what, text string, parts ...string) {
		t.Helper()

		for _, p := range parts {
			if !strings.Contains(text, p) {
				t.Errorf("%s does not say %q:\n%s", what, p, text)
			}
		}
	}

	hasNot := func(what, text string, parts ...string) {
		t.Helper()

		for _, p := range parts {
			if strings.Contains(text, p) {
				t.Errorf("%s says %q:\n%s", what, p, text)
			}
		}
	}

	if strings.Join(got.Screens, " ") != "none waiting member admin removed damaged none" || got.Elsewhere != "small" {
		t.Errorf("the screens: %v, elsewhere %q", got.Screens, got.Elsewhere)
	}

	// A day and a size in each language: Bulgarian with "г." and a comma.
	if got.EN.Day != "31 December 2026" || strings.Join(got.EN.Size, "|") != "900 B|1.5 KB|1.5 MB|50 MB" || got.EN.Time != "31 December 2026," {
		t.Errorf("English: %+v", got.EN)
	}

	if got.BG.Day != "31 декември 2026 г." || strings.Join(got.BG.Size, "|") != "900 B|1,5 KB|1,5 MB|50 MB" || got.BG.Time != "31 декември 2026 г.," {
		t.Errorf("Bulgarian: %+v", got.BG)
	}

	// A sentence that ends in a day has one full stop; days are counted.
	if len(got.BGEnding) != 1 || !strings.Contains(got.BGEnding[0], "след 12 дни, на 31 декември 2026 г. Поискайте") || strings.Contains(got.BGEnding[0], "г..") {
		t.Errorf("the licence ending, in Bulgarian: %q", got.BGEnding)
	}

	if len(got.BGGrace) != 1 || !strings.Contains(got.BGGrace[0], "изтече на 31 декември 2026 г. Всичко продължава да работи още 1 ден.") {
		t.Errorf("the days of grace, in Bulgarian: %q", got.BGGrace)
	}

	// Refusals are said in the page's language, never as the server's English.
	words := businessWords(t)
	wantWhy := []string{
		words["biz.lic.bad_signature"][1], words["biz.why.seats.full"][1], words["biz.why.held.signature"][1], words["biz.why.office.failed"][1],
		"Не е прозорецът.", words["biz.why.folder.away"][1], words["biz.why.office.failed"][1],
	}

	for i, want := range wantWhy {
		if i >= len(got.BGWhy) || got.BGWhy[i] != want || strings.Contains(got.BGWhy[i], "english") {
			t.Errorf("refusal %d is said as %q, want %q", i, got.BGWhy[i], want)
		}
	}

	// In no office.
	if got.None.Screen != "none" || strings.Join(got.None.Buttons, "|") != "Start an office|Join an office" {
		t.Errorf("in no office: %q %v", got.None.Screen, got.None.Buttons)
	}

	has("the page in no office", got.None.Text, "What Business adds", "A key comes from PN Scripts: office@pnscripts.com", "Everything that is free stays free")

	if strings.Join(got.StartFields, "|") != "INPUT biz-f-folder|INPUT biz-f-office|INPUT biz-f-me|TEXTAREA biz-f-key" {
		t.Errorf("the fields of starting an office: %v", got.StartFields)
	}

	if got.StartEmpty != "Fill in every field first." || got.PostedEmpty != 0 {
		t.Errorf("starting with nothing typed: %q, %d posts", got.StartEmpty, got.PostedEmpty)
	}

	if got.BadKey.Said != words["biz.lic.bad_shape"][0] || got.BadKey.Screen != "none" || got.BadKey.Kept != " /srv/office " {
		t.Errorf("a key that is none: %+v", got.BadKey)
	}

	// Started: the folder trimmed, the key sent whole and once, and never drawn.
	if len(got.Started.Post) != 2 || string(got.Started.Post[0]) != `"/api/business/start"` ||
		!strings.Contains(string(got.Started.Post[1]), `"folder":"/srv/office","name":"Example Office","key":"PNSB1.`) || !strings.Contains(string(got.Started.Post[1]), `"my_name":"Vera"`) {
		t.Errorf("what starting posted: %s", got.Started.Post)
	}

	if got.Started.Screen != "admin" || got.Started.KeyDrawn {
		t.Errorf("after starting: screen %q, the key drawn: %v", got.Started.Screen, got.Started.KeyDrawn)
	}

	has("the office after starting", got.Started.Text, "Example Office Ltd", "2 of 5 taken", "31 December 2026", "B-2026-0007", "Test licence")
	has("what starting said", got.Started.Said, "ABCD-EFGH-IJKL-MNOP")

	if strings.Join(got.AdminCards, " ") != "biz-office biz-forme biz-mine biz-people biz-rules biz-approvals biz-library biz-log biz-leave" {
		t.Errorf("the administrator's cards: %v", got.AdminCards)
	}

	if len(got.AdminLog) != 2 || got.AdminLog[0] != "intact, 3 lines" || got.AdminLog[1] != "broken at line 4: "+words["biz.why.audit.missing"][0] {
		t.Errorf("the verdicts of the log: %q", got.AdminLog)
	}

	// Newest first; a tool by its name in words.
	if len(got.AdminLines) != 3 || !strings.Contains(got.AdminLines[1], "tool send_mail") || !strings.Contains(got.AdminLines[1], "waiting") || !strings.Contains(got.AdminLines[2], "office started") {
		t.Errorf("the lines of the log: %q", got.AdminLines)
	}

	// A skill and an integration's tool are said by one fixed word, never
	// by a name somebody else gave them; and the line under a tool is the
	// program's own sentence, in the page's language.
	if len(got.AdminLines) != 3 || !strings.Contains(got.AdminLines[0], "a skill") || strings.Contains(got.AdminLines[0], "(a skill)") || strings.Contains(got.AdminLines[0], "tool ") {
		t.Errorf("a skill in the log: %q", got.AdminLines)
	}

	if strings.Join(got.AdminTexts, "|") != "A skill.|Sends a mail in your name.|Started the office Example Office" {
		t.Errorf("the lines under the entries: %q", got.AdminTexts)
	}

	if len(got.MemberLines) != 3 || !strings.HasSuffix(got.MemberLines[0], "Умение.") || !strings.Contains(got.MemberLines[0], "умение") ||
		!strings.HasSuffix(got.MemberLines[1], "Изпраща писмо от ваше име.") || !strings.HasSuffix(got.MemberLines[2], "Started the office Example Office") {
		t.Errorf("the log on a Bulgarian page: %q", got.MemberLines)
	}

	/*
	 * The number on the rail is what waits for this person: the requests
	 * of others. Hidden while only the person's own call waits for
	 * somebody else; counted from the list where the list was read, and
	 * from the status's count while it was not.
	 */
	if r := got.Rail; r.Admin != "hidden" || r.Member != "hidden" || r.Approver != "1" || r.Decided != "hidden" || r.ListUnread != "6" || r.Phone != "3" {
		t.Errorf("the count on the rail: %+v", r)
	}

	has("the library", got.AdminLibrary, "prices.pdf", "1.5 MB", "Added by Pat", "Not believed, and never loaded", "odd.pdf", words["biz.why.entry.signature"][0])

	if strings.Join(got.AdminWho, " ") != "biz-f-who-send=approvers biz-f-who-post=none biz-f-who-commit=none biz-f-who-files=none biz-f-who-purchase=none biz-f-who-delete=none" {
		t.Errorf("who approves each action: %v", got.AdminWho)
	}

	if said := strings.Join(got.EndedWords, " | "); said != "одобрено от Ann и изпълнено | одобрено от Ann, но изпълнението не успя | отказано от Ann | изтекло след седем дни"+
		" | одобрено от Ann, но нищо не потвърди, че е изпълнено. Съобщението може да е изпратено: погледнете в папката с изпратени, преди да го изпратите отново."+
		" | одобрено, но нищо не потвърди, че е изпълнено. Проверете, преди да го поискате отново." {
		t.Errorf("how an ended request is said: %s", said)
	}

	// A key that does not work today says so, and is not offered for use.
	has("a key whose period is over", got.KeyOver.Said, "The key's period is over.")

	if got.KeyOver.Use != 0 {
		t.Errorf("a key that does not work today is offered for use: %+v", got.KeyOver)
	}

	// A new key: said before it is used, used only on the second press.
	has("the new key before it is used", got.NewKey.Said, "This key is for Example Office Ltd: 9 seats, last day 31 December 2027, number B-2027-0001.")

	if got.NewKey.Used || strings.Join(got.NewKey.Posts, "") != "/api/business/licence/check" || !strings.Contains(strings.Join(got.NewKey.Buttons, "|"), "Use this key") {
		t.Errorf("checking a new key: %+v", got.NewKey)
	}

	if got.NewKeyUsed.Post != "/api/business/licence" || !got.NewKeyUsed.SameKey || got.NewKeyUsed.KeyDrawn {
		t.Errorf("using the new key: %+v", got.NewKeyUsed)
	}

	if !got.Close.Under || got.Close.Role != "dialog" || got.Close.Modal != "true" || got.Close.Posted || !strings.Contains(got.Close.Text, "ends the office for everybody") {
		t.Errorf("closing the office asks first: %+v", got.Close)
	}

	if !got.CloseCancelled.Gone || got.CloseCancelled.Posted {
		t.Errorf("after Cancel: %+v", got.CloseCancelled)
	}

	// A member, in Bulgarian.
	if got.Member.Screen != "member" || strings.Join(got.Member.Banners, " ") != "grace held away" {
		t.Errorf("a member: %q, banners %v", got.Member.Screen, got.Member.Banners)
	}

	if strings.Join(got.Member.Cards, " ") != "biz-office biz-mine biz-rules biz-approvals biz-library biz-log biz-people biz-leave" {
		t.Errorf("a member's cards: %v", got.Member.Cards)
	}

	if got.Member.Switches != 0 || got.Member.DoubleStop {
		t.Errorf("a member: %d switches in the rules, a double full stop: %v", got.Member.Switches, got.Member.DoubleStop)
	}

	for _, id := range got.Member.Selects {
		if strings.HasPrefix(id, "biz-f-who-") || strings.HasPrefix(id, "biz-f-role-") {
			t.Errorf("a member can choose %s", id)
		}
	}

	has("a member's page", got.Member.Text,
		"Офисът е спрян на този компютър", words["biz.why.held.rolled_back"][1], "Правилата, които вече имахте, продължават да важат",
		"Папката на офиса не е достъпна в момента", "3 реда за журнала и 1 искане за одобрение",
		"Лицензът на офиса изтече на 31 декември 2026 г. Всичко продължава да работи още 9 дни.",
		"Name the date in every offer.", "Браузър с вашите профили", "Само частен режим", "одобрителите", "Ask before mail to a client.")

	has("a member's requests", got.Member.Mine, "Send the offer to the client", "Чака Ann или Vera", "Още не е в папката на офиса", "Оттегляне",
		"отказано от Ann", "Not <b>yet</b>.", words["biz.rs.stopped"][1])

	has("leaving", got.Leave, "Остават: вашите разговори, памет, документи, правила и настройки")

	// An approver.
	if strings.Join(got.Approver.Cards[:2], " ") != "biz-office biz-forme" || got.Approver.Markup != 0 {
		t.Errorf("an approver's cards: %v, %d pieces of markup drawn", got.Approver.Cards, got.Approver.Markup)
	}

	has("what waits for an approver", got.Approver.ForMe, "Pat asks: Sending", "With: tool send_mail", "Send <img src=x> to all", "shown as text, not an instruction")

	if len(got.Decided) != 2 || string(got.Decided[1]) != `{"id":"q9","yes":true,"note":"Go ahead."}` {
		t.Errorf("approving posted %s", got.Decided)
	}

	// Waiting, removed, damaged.
	if got.Waiting.Screen != "waiting" || strings.Join(got.Waiting.Groups, " ") != "ABCD EFGH IJKL MNOP" || !strings.Contains(strings.Join(got.Waiting.Buttons, "|"), "Take the request back") {
		t.Errorf("waiting to be accepted: %+v", got.Waiting)
	}

	has("waiting to be accepted", got.Waiting.Text, "Waiting to be accepted", "You asked to join as Vera")

	if got.Removed.Screen != "removed" || strings.Join(got.Removed.Buttons, "|") != "Clear the office from this computer" {
		t.Errorf("removed: %+v", got.Removed)
	}

	if got.Damaged.Screen != "damaged" || strings.Join(got.Damaged.Buttons, "|") != "Remove the file" || !strings.Contains(got.Damaged.Text, words["biz.why.state.plain"][0]) ||
		!strings.Contains(got.Damaged.Text, words["biz.damaged.none"][0]) {
		t.Errorf("a file that cannot be used: %+v", got.Damaged)
	}

	// The look before joining.
	if got.Look.Joined || strings.Join(got.Look.Groups, " ") != "ABCD EFGH IJKL MNOP" {
		t.Errorf("the look: joined already %v, groups %v", got.Look.Joined, got.Look.Groups)
	}

	has("the look before joining", got.Look.Text, "Is this your office?", "Example Office Ltd", "2 of 5", "Compare these four groups",
		"This office keeps a log of what your assistant does", "Never what you say, and never its answers", "The office may set rules",
		"It has 1 rule in words now.", "Switched off for everybody: A browser signed in as you.", "Private only", "A second person's yes is needed for: Sending.",
		"what its card says is written to the office folder for the approvers. That can include the text to be sent.")

	if len(got.Joined.Post) != 2 || string(got.Joined.Post[1]) != `{"folder":"/srv/office","my_name":"Pat","fingerprint":"ABCD-EFGH-IJKL-MNOP"}` || got.Joined.Screen != "waiting" {
		t.Errorf("joining: %s, then %q", got.Joined.Post, got.Joined.Screen)
	}

	/*
	 * After the review of 2.0.0.
	 */
	rv := got.Review

	// Accepting sends the key the page showed, always.
	if rv.Accept["key"] != "QRST-UVWX" || rv.Accept["seat"] != "s3" || rv.Accept["role"] != "approver" || rv.AcceptPlain["key"] != "" || rv.AcceptPlain["role"] != "member" {
		t.Errorf("what accepting sends: %v, %v", rv.Accept, rv.AcceptPlain)
	}

	// The file deleted: nothing is shed, and the two ways on.
	if rv.Missing.Screen != "damaged" || strings.Join(rv.Missing.Buttons, "|") != "Leave the office|Leave and join again" {
		t.Errorf("the office's file deleted: %q, %v", rv.Missing.Screen, rv.Missing.Buttons)
	}

	has("the office's file deleted", rv.Missing.Text, words["biz.why.state.missing"][0], "The office's rules keep applying on this computer", "nothing can be sent for approval",
		"Example Office", "A browser signed in as you", "A second person's yes is needed for: Sending.")
	hasNot("the office's file deleted", rv.Missing.Text, "Remove the file", "Nothing of the office applies")

	has("the office's file deleted, in Bulgarian", rv.MissingBG.Text, words["biz.why.state.missing"][1], "Правилата на офиса продължават да важат на този компютър")

	if strings.Join(rv.MissingBG.Buttons, "|") != "Напускане на офиса|Напускане и ново присъединяване" {
		t.Errorf("the buttons in Bulgarian: %v", rv.MissingBG.Buttons)
	}

	has("leaving from a file that is gone", rv.LeaveAsk, "The administrator sees that you left.")
	has("joining again", rv.RejoinAsk, "asks to join it again, as a new seat", "The administrator has to accept you again.")

	if len(rv.Rejoin.Left) != 2 || string(rv.Rejoin.Left[0]) != `"/api/business/leave"` || rv.Rejoin.Screen != "none" || rv.Rejoin.Folder != "/srv/office" || rv.Rejoin.Me != "Pat" ||
		rv.Rejoin.Said != words["biz.rejoin.done"][0] {
		t.Errorf("leaving and joining again: %+v", rv.Rejoin)
	}

	has("the look when joining again", rv.SameKey, "This is the key of the office this computer was in.")

	// A cut request says so, by how much, in both languages.
	if len(rv.Cut.Lines) != 1 || !strings.Contains(rv.Cut.Lines[0], "2500 more characters of it are not shown here") || !strings.Contains(rv.Cut.Lines[0], "ask Pat for the whole text") ||
		!strings.Contains(rv.Cut.One, "1 more character of it is not shown") || rv.Cut.None != "" {
		t.Errorf("a cut request: %+v", rv.Cut)
	}

	has("a cut request", rv.Cut.Card, "To: client@example.org. Subject: Our offer. Attached: prices.pdf", "(2500 more characters not shown)")

	if len(rv.CutBG) != 2 || !strings.Contains(rv.CutBG[0], "още 2500 знака от нея не са показани тук") || !strings.Contains(rv.CutBG[1], "още 1 знак от нея не е показан тук") {
		t.Errorf("a cut request in Bulgarian: %q", rv.CutBG)
	}

	// A log that is shorter than it was.
	if !rv.LogCut.Bad || rv.LogCut.Text != "cut after line 4: "+words["biz.why.audit.cut"][0] || !rv.LogCutBG.Bad || rv.LogCutBG.Text != "отрязан след ред 4: "+words["biz.why.audit.cut"][1] {
		t.Errorf("a log that was cut: %+v, %+v", rv.LogCut, rv.LogCutBG)
	}

	// Somebody else under this seat, said to a seat that waits.
	if len(rv.HeldWaiting) != 1 || !strings.Contains(rv.HeldWaiting[0], words["biz.why.held.seat_key"][0]) || strings.Contains(rv.HeldWaiting[0], "keep applying") {
		t.Errorf("held while waiting: %q", rv.HeldWaiting)
	}

	// Over by this computer's clock: a member may join again.
	if strings.Join(rv.Ended.Buttons, "|") != "Leave the office|Leave and join again" || !strings.Contains(rv.Ended.Leave, "its clock was wrong") ||
		strings.Join(rv.EndedAdmin, "|") != "Close the office" {
		t.Errorf("an office that is over: %+v, the administrator %v", rv.Ended, rv.EndedAdmin)
	}

	if len(rv.Carrying) != 1 || rv.Carrying[0] != "Being copied now: catalogue.pdf, 12 MB of 50 MB." {
		t.Errorf("a large file on its way: %q", rv.Carrying)
	}

	if len(rv.Last) == 0 || !strings.HasPrefix(rv.Last[0], "Last line written: ") || !strings.Contains(rv.Last[0], "2026") {
		t.Errorf("when a seat last wrote: %q", rv.Last)
	}

	// The second review and the pictures.
	p2 := got.Pass2

	if p2.Lead != "Инструмент на интеграция. | Notes: send_message" {
		t.Errorf("the program's sentence in a request, on a Bulgarian page: %q", p2.Lead)
	}

	if p2.Cut != "Изпраща писмо от ваше име. | To: x | Dear … (още 97 знака не са показани)" || p2.Cut1 != "Dear … (още 1 знак не е показан)" {
		t.Errorf("the cut mark on a Bulgarian page: %q, %q", p2.Cut, p2.Cut1)
	}

	if p2.Typed != "To: x | (5 more characters not shown) and more" {
		t.Errorf("words somebody typed that look like the mark were changed: %q", p2.Typed)
	}

	if p2.En != "Sends a mail in your name. | Dear … (97 more characters not shown)" {
		t.Errorf("a cut request on an English page: %q", p2.En)
	}

	if p2.Decision != "одобрено" {
		t.Errorf("a line of the kind decision is named %q", p2.Decision)
	}

	if len(p2.Hint) != 1 || !strings.Contains(p2.Hint[0], "read out the fingerprint") || !strings.Contains(p2.Hint[0], "accept only when it is the one shown here") {
		t.Errorf("the administrator is not told to compare the fingerprint: %q", p2.Hint)
	}

	if p2.Note != "textarea Ask before mail to a client." {
		t.Errorf("the note of an approval rule is in a field that cuts it: %q", p2.Note)
	}

	if p2.People != 3 {
		t.Errorf("%d rows of people are laid out in columns, want the two seats and the one asking", p2.People)
	}

	if p2.Saved != "Saved 2 lines as office-log-2026-12-19.csv in ~/Documents" {
		t.Errorf("where the log was saved: %q", p2.Saved)
	}

	if len(p2.Moved) != 1 || !strings.Contains(p2.Moved[0], words["biz.why.folder.moved"][0]) {
		t.Errorf("a folder that is not where it was: %q", p2.Moved)
	}

	// A paired phone: the few lines, read from the one route it reaches.
	if got.Phone.Screen != "small" || len(got.Phone.Buttons) != 0 || got.Phone.Fields != 0 || strings.Join(got.Phone.Asked, " ") != "/api/business" {
		t.Errorf("a paired phone: %q, buttons %v, %d fields, asked %v", got.Phone.Screen, got.Phone.Buttons, got.Phone.Fields, got.Phone.Asked)
	}

	has("a paired phone", got.Phone.Text, "Example Office", "място в офиса", "папката не е достъпна", "2 ваши действия чакат одобрение от друг човек в офиса.", "3 искания на други хора чакат вашето одобрение.",
		"Name the date in every offer.", "Браузър с вашите профили", "Офисът се управлява в прозореца на асистента, на компютъра.")
	hasNot("a paired phone", got.Phone.Text, "ABCD", "/srv/office")
}
