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
 * Interface 2.0 step 12: the first run's guide (profiles.js, firstrun.js),
 * the pairing code as a picture (pairbox.js), the phone's own pages
 * (pairing.js) and a download's card (downloads.js). The scripts run in
 * node on the small fake page of the other page tests.
 */

var firstRunScripts = []string{"profiles.js", "firstrun.js", "pairbox.js", "pairing.js", "downloads.js", "localmodel.js"}

const firstRunDOM = stepDOM + `
Object.defineProperty(El.prototype, 'style', { get() { return this.css || (this.css = {}); } });
if (!El.prototype.replaceChildren) El.prototype.replaceChildren = function (...kids) { this.children = []; this.text = ''; for (const k of kids) this.appendChild(k); };
El.prototype.dispatchEvent = function (e) { fire(this, e.type, e); };
Object.defineProperty(El.prototype, 'value', { get() { return this.val === undefined ? '' : this.val; }, set(v) { this.val = String(v); } });
const posts = [];
const gets = [];
let answers = {};
fetch_ = async (url, init) => {
    const method = (init && init.method) || 'GET';
    (method === 'GET' ? gets : posts).push(method === 'GET' ? url : url + ' ' + ((init && init.body) || ''));
    const a = answers[method + ' ' + url];
    const got = await (typeof a === 'function' ? a(init) : a);
    if (!got) return { ok: false, status: 404, json: async () => ({ error: 'nothing here' }) };
    return { ok: (got.status || 200) < 400, status: got.status || 200, json: async () => got.body };
};
window.pnDesk = { read: (p, init) => Object.assign({ headers: { 'X-PN-Desk': 'k' } }, init || {}), refused: () => false };
const ids = (...names) => names.map((id) => h('div', { id }));
const press = (e) => e.click();
`

func runFirst(t *testing.T, script string) map[string]json.RawMessage {
	t.Helper()

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	for _, name := range firstRunScripts {
		src, err := assets.ReadFile("assets/js/" + name)
		if err != nil {
			t.Fatal(err)
		}

		os.WriteFile(filepath.Join(dir, name), src, 0o644)
	}

	catalogue, err := os.ReadFile(filepath.Join("..", "profiles", "catalogue.json"))
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(firstRunDOM+`
const catalogue = `+string(catalogue)+`;
(async () => {
`+script+`
console.log(JSON.stringify(out));
process.exit(0);
})().catch((e) => { console.log(JSON.stringify({ error: String(e && e.stack || e) })); process.exit(0); });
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

// The guide's page: the dialog with everything the two scripts draw into,
// the conversation's box behind it, and the profiles as the server says
// them.
const guidePage = `
const shellEl = h('div', { class: 'shell' }, h('textarea', { id: 'input' }));
const first = h('div', { id: 'first-profiles', hidden: '' },
    h('ol', { id: 'fp-steps' }, h('li', { 'data-step': '1' }), h('li', { class: 'fp-step-line' }), h('li', { 'data-step': '2' }), h('li', { class: 'fp-step-line' }), h('li', { 'data-step': '3' })),
    h('h1', { id: 'fp-title' }), h('p', { id: 'fp-lead' }),
    h('div', { id: 'fp-step-1' }, h('div', { id: 'fp-groups' }), h('p', { id: 'fp-none', hidden: '' }), h('input', { id: 'fp-search' }), h('button', { id: 'fp-all' }), h('span', { id: 'fp-count' }), h('p', { id: 'fp-gives' })),
    h('div', { id: 'fp-step-2', hidden: '' }, h('div', { id: 'fp-examples' })),
    h('div', { id: 'fp-step-3', hidden: '' }, h('div', { id: 'fp-phone' })),
    h('div', { id: 'fp-prep', hidden: '' }), h('p', { id: 'fp-said', hidden: '' }),
    h('button', { id: 'fp-lang-bg' }), h('button', { id: 'fp-lang-en' }), h('button', { id: 'fp-go' }), h('button', { id: 'fp-later' }));
for (const c of [shellEl, first]) body.appendChild(c);
document.readyState = 'complete';
const E = (id) => document.getElementById(id);
E('fp-search').value = '';
let state = { answered: false, chosen: [], groups: [], catalogue };
answers['GET /api/profiles'] = () => ({ body: state });
answers['POST /api/profiles'] = (init) => { state = Object.assign({}, state, { answered: true, chosen: JSON.parse(init.body).chosen }); return { body: state }; };
answers['GET /api/pulls'] = { body: { pulls: [] } };
const cards = () => E('fp-groups').children.map((c) => c.dataset.profile);
const pressed = () => E('fp-groups').children.filter((c) => c.getAttribute('aria-pressed') === 'true').map((c) => c.dataset.profile);
const card = (key) => E('fp-groups').children.find((c) => c.dataset.profile === key);
const type = (text) => { E('fp-search').value = text; fire(E('fp-search'), 'input', {}); };
const stepNow = () => [1, 2, 3].filter((n) => !E('fp-step-' + n).hidden).join(',') + ':' + E('fp-steps').children.filter((li) => li.getAttribute('aria-current') === 'step').map((li) => li.dataset.step).join(',');
const typed = [];
E('input').value = '';
E('input').addEventListener('input', () => typed.push(E('input').value));
load('pairbox.js'); load('downloads.js'); load('firstrun.js'); load('profiles.js');
await settle();
`

func TestTheFirstStepShowsEightCardsASearchAndEveryProfile(t *testing.T) {
	got := runFirst(t, guidePage+`
out.shown = [first.hidden, shellEl.inert, stepNow(), E('fp-title').dataset.i18n];
out.cards = cards();
out.line = card('office').querySelector('.fp-card-what').textContent;
out.count = E('fp-count').textContent;
out.more = [E('fp-all').textContent, E('fp-all').getAttribute('aria-expanded')];

press(card('office'));
out.one = [pressed(), E('fp-count').textContent, card('office').querySelector('.fp-card-mark').textContent];

// The search is over all of them, by either language's name or line.
type('кола');
out.found = cards();
type('warning lights');
out.foundByLine = cards();
press(card('car'));
type('zzzz');
out.none = [cards().length, E('fp-none').hidden];
type('');
out.kept = [cards(), pressed(), E('fp-none').hidden];

// Every profile, and everything as one choice with them.
press(E('fp-all'));
out.all = [cards().length, cards()[cards().length - 1], E('fp-all').getAttribute('aria-expanded'), E('fp-all').textContent];
press(card('all'));
out.everything = [pressed(), E('fp-count').textContent];
press(card('office'));
out.back = [pressed(), E('fp-count').textContent];
press(E('fp-all'));
out.fewer = cards().length;

// Nothing was saved by choosing: Continue saves, the old way.
out.before = posts.slice();
type('кола'); press(card('car')); type('');
press(E('fp-go'));
await settle();
out.saved = posts.slice();
out.next = [first.hidden, stepNow(), E('fp-title').dataset.i18n];
`)

	want(t, got, map[string]string{
		"shown":       `[false,true,"1:1","first.title"]`,
		"cards":       `["office","smallbiz","student","home","money","writing","languages","photo"]`,
		"line":        `"Contracts, spreadsheets, mail, calendar"`,
		"count":       `"first.count{\"n\":0}"`,
		"more":        `["first.all{\"n\":30}","false"]`,
		"one":         `[["office"],"first.count{\"n\":1}","✓"]`,
		"found":       `["car"]`,
		"foundByLine": `["car"]`,
		"none":        `[0,false]`,
		"kept":        `[["office","smallbiz","student","home","money","writing","languages","photo","car"],["office","car"],true]`,
		"all":         `[31,"all","true","first.fewer"]`,
		"everything":  `[["all"],"first.countAll"]`,
		"back":        `[["office"],"first.count{\"n\":1}"]`,
		"fewer":       `8`,
		"before":      `[]`,
		"saved":       `["/api/profiles {\"chosen\":[\"office\",\"car\"]}"]`,
		"next":        `[false,"2:2","first.taskTitle"]`,
	})
}

func TestTheGuideGoesOnToAFirstTaskAndAPhoneAndEveryStepSkips(t *testing.T) {
	got := runFirst(t, guidePage+`
// "Later" is an answer, saved as before, and the guide goes on.
press(E('fp-later'));
await settle();
out.later = [posts.slice(), stepNow(), E('fp-go').hidden, E('fp-later').dataset.i18n];
out.general = E('fp-examples').children.map((b) => b.dataset.example);

// Skipped: the phone, with its own way out and no main button yet.
press(E('fp-later'));
await settle();
out.phone = [stepNow(), E('fp-title').dataset.i18n, E('fp-go').hidden, E('fp-later').dataset.i18n];
out.asksNothing = posts.length;

// Skipped too: the guide is gone and everything is in reach again.
press(E('fp-later'));
await settle();
out.done = [first.hidden, shellEl.inert, window.pnFirstRun.open()];
out.postsInAll = posts.slice();

// And does not come back with the next reading of the profiles.
window.dispatchEvent({ type: 'pn-extras' });
await settle();
out.again = first.hidden;
`)

	want(t, got, map[string]string{
		"later":       `[["/api/profiles {\"chosen\":[]}"],"2:2",true,"first.skip"]`,
		"general":     `["states.ex.remind","states.ex.find","states.ex.translate","states.ex.remember"]`,
		"phone":       `["3:3","first.phoneTitle",true,"first.phoneLater"]`,
		"asksNothing": `1`,
		"done":        `[true,false,false]`,
		"postsInAll":  `["/api/profiles {\"chosen\":[]}"]`,
		"again":       `true`,
	})

	// The examples fit what was chosen; pressing one puts it in the box
	// and sends nothing.
	got = runFirst(t, guidePage+`
press(card('office')); press(card('money'));
press(E('fp-go'));
await settle();
out.fitting = E('fp-examples').children.map((b) => b.dataset.example);
const before = posts.length;
press(E('fp-examples').children[1]);
await settle();
out.taken = [E('input').value, typed, focused === E('input'), first.hidden, shellEl.inert];
out.sent = posts.slice(before);
`)

	want(t, got, map[string]string{
		"fitting": `["first.ex.office","first.ex.money","states.ex.remind","states.ex.find"]`,
		"taken":   `["first.ex.money",["first.ex.money"],true,true,false]`,
		"sent":    `[]`,
	})

	// Answered before: the guide is never shown.
	got = runFirst(t, strings.Replace(guidePage, "answered: false", "answered: true", 1)+`
out.shown = [first.hidden, shellEl.inert, posts.length];
`)

	want(t, got, map[string]string{"shown": `[true,false,0]`})
}

func TestThePhoneStepAsksForACodeOnlyWhenPressedAndLeavesTheNetworkToThePerson(t *testing.T) {
	got := runFirst(t, guidePage+`
let paired = { devices: [{ id: 'OLD', name: 'tablet' }], reach: 'here', code: '', fingerprint: 'AA:BB' };
const withCode = () => Object.assign({}, paired, { code: 'ABC234', code_until: new Date(Date.now() + 170000).toISOString(),
    pairing: { door: 'open', lasts: 180, links: [{ address: 'https://192.168.1.4:8791', link: 'https://192.168.1.4:8791/#pair=ABC234', rows: ['101', '010', '111'] }] } });
answers['GET /api/paired'] = () => ({ body: paired });
answers['POST /api/pair/offer'] = () => { paired = withCode(); return { body: { code: 'ABC234', door: 'open' } }; };
answers['POST /api/pair/stop'] = () => { paired = Object.assign({}, paired, { code: '', pairing: null }); return { body: { stopped: true } }; };
answers['POST /api/reach'] = () => { paired = Object.assign({}, paired, { reach: 'network' }); return { body: { reach: 'network', now: true } }; };
press(E('fp-later')); await settle();
press(E('fp-later')); await settle();
const P = E('fp-phone');
const text = () => P.children.map((c) => c.id || c.cls()[0]).join(',');

// Nothing is asked of the program until the person asks for a code.
out.first = [text(), posts.slice(1)];
press(E('fp-phone-show')); await settle();
out.offered = posts.slice(1);
out.code = [text(), P.querySelector('.pair-qr-code').textContent.split(' · ')[0], P.querySelector('.pair-qr-frame').dataset.link, !!P.querySelector('svg')];
out.print = P.querySelector('.pair-qr-print').textContent;

// Hidden again: taken back, in the window.
press(E('fp-phone-stop')); await settle();
out.hidden = [text(), posts.slice(2)];

// A phone used the code. It is named, the main button appears, and the
// network stays shut until the person says so.
press(E('fp-phone-show')); await settle();
paired = Object.assign({}, paired, { code: '', pairing: null, devices: paired.devices.concat([{ id: 'NEW', name: 'My phone' }]) });
press(E('fp-phone-stop')); await settle();
window.dispatchEvent({ type: 'pn-first-run' });
out.paired = [text(), P.querySelector('.fp-phone-done').textContent, E('fp-go').hidden, E('fp-go').dataset.i18n, E('fp-later').hidden];
out.notYetAllowed = posts.filter((p) => p.startsWith('/api/reach')).length;
press(E('fp-phone-reach')); await settle();
out.allowed = [posts.filter((p) => p.startsWith('/api/reach')), text(), P.querySelector('.fp-phone-said').textContent];

// Done: nothing more is posted, the guide is gone.
const n = posts.length;
press(E('fp-go')); await settle();
out.end = [first.hidden, posts.length - n];
`)

	want(t, got, map[string]string{
		"first":         `["fp-phone-note,fp-phone-note,fp-phone-show,fp-phone-said,fp-phone-quiet",[]]`,
		"offered":       `["/api/pair/offer {\"can\":\"limited\"}"]`,
		"code":          `["fp-pair,fp-phone-stop,fp-phone-said,fp-phone-quiet","pairq.code{\"code\":\"ABC 234\"}","https://192.168.1.4:8791/#pair=ABC234",true]`,
		"print":         `"AA:BB"`,
		"hidden":        `["fp-phone-note,fp-phone-note,fp-phone-show,fp-phone-said,fp-phone-quiet",["/api/pair/stop {}"]]`,
		"paired":        `["fp-phone-done,fp-phone-note,fp-phone-note,fp-phone-reach,fp-phone-said,fp-phone-quiet","first.phoneDone{\"name\":\"My phone\"}",false,"first.done",true]`,
		"notYetAllowed": `0`,
		"allowed":       `[["/api/reach {\"reach\":\"network\"}"],"fp-phone-done,fp-phone-note,fp-phone-said,fp-phone-quiet","reach.saidNetworkNow"]`,
		"end":           `[true,0]`,
	})

	// Leaving with a code nobody used takes the code back.
	got = runFirst(t, guidePage+`
let paired = { devices: [], reach: 'here', code: '' };
answers['GET /api/paired'] = () => ({ body: paired });
answers['POST /api/pair/offer'] = () => { paired = { devices: [], reach: 'here', code: 'ABC234', pairing: { door: 'open', links: [] } }; return { body: {} }; };
answers['POST /api/pair/stop'] = () => ({ body: { stopped: true } });
press(E('fp-later')); await settle();
press(E('fp-later')); await settle();
press(E('fp-phone-show')); await settle();
press(E('fp-later')); await settle();
out.left = [first.hidden, posts.slice(-1)[0]];
`)

	want(t, got, map[string]string{"left": `[true,"/api/pair/stop "]`})
}

func TestThePairingPictureIsDarkOnWhiteWithItsQuietBorder(t *testing.T) {
	got := runFirst(t, `
load('pairbox.js');
const B = window.pnPairBox;
const rows = ['1101', '0010', '1111', '1000'];
const svg = B.picture(rows);
const [back, dark] = svg.children;
out.frame = [svg.getAttribute('viewBox'), svg.getAttribute('role'), svg.getAttribute('aria-label'), back.getAttribute('width'), back.getAttribute('height'), back.getAttribute('fill'), dark.getAttribute('fill')];

// The path back into modules: every box is a run in one row, four
// modules in from the edge on every side.
const seen = rows.map((r) => r.split('').map(() => '0'));
for (const m of dark.getAttribute('d').matchAll(/M(\d+) (\d+)h(\d+)v1h-(\d+)z/g)) {
    const [x, y, w, back] = m.slice(1).map(Number);
    if (w !== back) throw new Error('a box that does not close');
    for (let i = 0; i < w; i++) seen[y - 4][x - 4 + i] = '1';
}
out.same = seen.map((r) => r.join('')).join('|') === rows.join('|');

const box = h('div');
const keep = {};
const body = { code: 'ABC234', code_until: new Date(Date.now() + 170000).toISOString(), fingerprint: 'AA:BB',
    pairing: { door: 'open', links: [
        { address: 'https://192.168.1.4:8791', link: 'https://192.168.1.4:8791/#pair=ABC234', rows },
        { address: 'https://172.17.0.1:8791', link: 'https://172.17.0.1:8791/#pair=ABC234', rows: ['1'] }] } };
out.drawn = B.draw(box, body, keep);
out.words = [box.querySelector('.pair-qr-code').textContent, box.querySelector('.pair-qr-type').textContent, box.querySelector('.pair-qr-frame').dataset.link];
const radios = box.querySelectorAll('input');
out.choice = radios.map((r) => [r.value, r.checked]);
radios[1].checked = true; fire(radios[1], 'change', {});
out.other = [box.querySelector('.pair-qr-frame').dataset.link, keep.address, box.querySelectorAll('input').map((r) => r.checked)];

// Nothing answers a phone: the code and the reason, no picture.
out.shut = [B.draw(box, { code: 'ABC234', pairing: { door: 'shut', door_why: 'the port is taken', links: [] } }, {}), !!box.querySelector('svg'), box.querySelector('.pair-qr-bad').textContent];
out.alone = [B.draw(box, { code: 'ABC234', pairing: { door: 'open', links: [] } }, {}), box.querySelector('.pair-qr-bad').textContent];
out.noCode = [B.draw(box, { code: '', pairing: null }, {}), box.children.length];
out.left = [B.leftWords(new Date(Date.now() + 170000).toISOString()), B.leftWords(new Date(Date.now() + 80000).toISOString()), B.leftWords(new Date(Date.now() + 20000).toISOString())];
`)

	want(t, got, map[string]string{
		"frame":  `["0 0 12 12","img","pairq.picture","12","12","#ffffff","#000000"]`,
		"same":   `true`,
		"drawn":  `true`,
		"words":  `["pairq.code{\"code\":\"ABC 234\"} · pairq.leftMany{\"n\":3}","pairq.orType{\"address\":\"https://192.168.1.4:8791\"}","https://192.168.1.4:8791/#pair=ABC234"]`,
		"choice": `[["https://192.168.1.4:8791",true],["https://172.17.0.1:8791",false]]`,
		"other":  `["https://172.17.0.1:8791/#pair=ABC234","https://172.17.0.1:8791",[false,true]]`,
		"shut":   `[true,false,"pairq.doorShut{\"why\":\"the port is taken\"}"]`,
		"alone":  `[true,"pairq.noNetwork"]`,
		"noCode": `[false,0]`,
		"left":   `["pairq.leftMany{\"n\":3}","pairq.leftOne","pairq.leftUnder"]`,
	})
}

// The phone's page: what its address, the program and a press say.
const phonePage = `
document.readyState = 'complete';
const order = [];
const place = { hash: HASH, pathname: '/', search: '', protocol: 'https:', reloaded: 0, reload() { this.reloaded++; } };
window.location = place;
window.history = { replaceState(_s, _t, to) { order.push('address ' + to); place.hash = ''; } };
window.pnLang = () => 'bg';
let status = { status: 401, body: { error: 'this device is not paired with this assistant' } };
answers['GET /api/status'] = () => { order.push('status'); return status; };
const E = (id) => document.getElementById(id);
const steps = () => body.querySelectorAll('.pairing-step').map((p) => p.dataset.i18n).join(',');
load('pairing.js');
await settle();
`

func TestThePhonePageTakesTheCodeFromTheLinkAndWaitsForThePress(t *testing.T) {
	got := runFirst(t, strings.Replace(phonePage, "HASH", "'#pair=abc234'", 1)+`
// Out of the address bar before anything is asked, and into the field.
out.order = order.slice(0, 2);
out.screen = [steps(), E('pairing-title').dataset.i18n, E('claim-code').value, body.querySelectorAll('button').filter((b) => b.dataset.languageChoice).map((b) => b.dataset.languageChoice + b.getAttribute('aria-pressed'))];
out.said = body.querySelectorAll('p').map((p) => p.dataset.i18n).filter(Boolean);
out.claimed = posts.length;

// The press claims, and the page says what it is connected to and what
// is left, without opening anything.
answers['POST /api/pair/claim'] = { body: { device: 'D1', name: 'My phone', can: 'limited', computer: 'desk', open: false } };
E('claim-name').value = 'My phone';
press(body.querySelector('.pairing-go'));
await settle();
out.posted = posts.slice();
out.done = [steps(), E('pairing-title').dataset.i18n, place.reloaded];
out.rows = body.querySelectorAll('.pairing-row').map((r) => (r.hidden ? '-' : '') + r.querySelector('.pairing-row-name').textContent);
out.plain = body.querySelectorAll('p').map((p) => p.dataset.i18n).filter(Boolean);

// "To the conversation" asks first: not answered yet, said so.
status = { status: 403, body: { reach: 'here' } };
press(body.querySelector('.pairing-go'));
await settle();
out.notYet = [body.querySelector('.pairing-said').textContent, place.reloaded];
status = { status: 200, body: {} };
press(body.querySelector('.pairing-go'));
await settle();
out.opened = place.reloaded;
`)

	want(t, got, map[string]string{
		"order":   `["address /","status"]`,
		"screen":  `["pairp.step2","pairp.title","ABC 234",["bgtrue","enfalse"]]`,
		"said":    `["pairp.step2","pairp.how","pairp.filled","pairp.camera"]`,
		"claimed": `0`,
		"posted":  `["/api/pair/claim {\"code\":\"ABC 234\",\"name\":\"My phone\"}"]`,
		"done":    `["pairp.step3","pairp.doneTitle",0]`,
		"rows":    `["pairp.connectedTo{\"computer\":\"desk\"}","pairp.leftName","pairp.homeName","pairp.netName","pairp.memoryName"]`,
		"plain":   `["pairp.step3","pairp.doneLead","pairp.notYet"]`,
		"notYet":  `["pairp.notOpenYet",0]`,
		"opened":  `1`,
	})

	// Typed by hand: no code in the address, the field is empty, and an
	// empty press claims nothing.
	got = runFirst(t, strings.Replace(phonePage, "HASH", "''", 1)+`
out.screen = [order, E('claim-code').value, body.querySelectorAll('p').map((p) => p.dataset.i18n).filter(Boolean)];
press(body.querySelector('.pairing-go'));
await settle();
out.empty = [posts.length, body.querySelector('.pairing-said').textContent];
`)

	want(t, got, map[string]string{
		"screen": `[["status"],"",["pairp.step2","pairp.how","pairp.type","pairp.camera"]]`,
		"empty":  `[0,"reach.typeCode"]`,
	})

	// What is not a pairing code is not put anywhere, and the address is
	// left as it was.
	for _, hash := range []string{`'#pair=<img src=x>'`, `'#pair=ABC234&x=1'`, `'#other=ABC234'`, `'#pair='`, `'#pair=AAAAAAAAAAAAAAAAAAAAAAAA'`} {
		got = runFirst(t, strings.Replace(phonePage, "HASH", hash, 1)+`
out.screen = [order, E('claim-code').value];
`)

		want(t, got, map[string]string{"screen": `[["status"],""]`})
	}

	// A phone already paired that the computer does not answer yet is
	// told that, not asked for a code again; the phone that is let in
	// sees none of this.
	got = runFirst(t, strings.Replace(strings.Replace(phonePage, "HASH", "''", 1),
		"let status = { status: 401, body: { error: 'this device is not paired with this assistant' } };",
		"let status = { status: 403, body: { reach: 'here' } };", 1)+`
out.waiting = [steps(), body.querySelectorAll('.pairing-row').map((r) => (r.hidden ? '-' : '') + r.querySelector('.pairing-row-name').textContent)[0], !!E('claim-code')];
`)

	want(t, got, map[string]string{"waiting": `["pairp.step3","pairp.connected",false]`})

	got = runFirst(t, strings.Replace(strings.Replace(phonePage, "HASH", "'#pair=ABC234'", 1),
		"let status = { status: 401, body: { error: 'this device is not paired with this assistant' } };",
		"let status = { status: 200, body: {} };", 1)+`
out.letIn = [body.querySelectorAll('.pairing').length, order[0]];
`)

	want(t, got, map[string]string{"letIn": `[0,"address /"]`})
}

func TestADownloadsCardSaysWhatWasMeasuredAndPausesAndContinues(t *testing.T) {
	got := runFirst(t, `
document.readyState = 'complete';
const box = h('div', { id: 'box', hidden: '' });
body.appendChild(box);
let pulls = [];
let shown = false;
answers['GET /api/pulls'] = () => ({ body: { pulls } });
answers['POST /api/models/pull/pause'] = () => { pulls = pulls.map((p) => Object.assign({}, p, { paused: true, seconds_left: undefined })); return { body: {} }; };
answers['POST /api/models/pull'] = () => { pulls = pulls.map((p) => Object.assign({}, p, { paused: false })); return { body: {} }; };
load('downloads.js');
const D = window.pnDownloads;
D.watch(() => box, () => shown);
await settle();

// Nobody looks: nothing is read.
out.unseen = gets.length;

// Nothing is coming: nothing is shown.
shown = true;
await D.look();
out.none = [box.hidden, box.children.length];

pulls = [{ name: 'small', percent: 64, done: 640000000, total: 1000000000, seconds_left: 120, paused: false, failed: false }];
await D.look();
const C = () => box.querySelector('.dl-card');
const acts = () => C().querySelectorAll('button').map((b) => b.dataset.act + ':' + b.textContent);
out.coming = [box.hidden, C().querySelector('.dl-title').textContent, C().querySelector('.dl-state').textContent, C().querySelector('.dl-bar').getAttribute('aria-valuenow'), C().querySelector('.dl-fill').style.width, acts()];

// No speed measured: no time is said.
pulls = [Object.assign({}, pulls[0], { seconds_left: undefined })];
await D.look();
out.noTime = C().querySelector('.dl-state').textContent;

// Details: the numbers, and why there is no time yet.
press(C().querySelectorAll('button')[1]);
out.details = [C().querySelector('.dl-details').textContent, C().querySelectorAll('button')[1].getAttribute('aria-expanded')];
press(C().querySelectorAll('button')[1]);
out.closed = !!C().querySelector('.dl-details');

press(C().querySelectorAll('button')[0]);
await settle();
out.paused = [posts.slice(), C().querySelector('.dl-state').textContent, acts()[0], C().querySelector('.dl-fill').cls().includes('is-still')];
press(C().querySelectorAll('button')[0]);
await settle();
out.again = [posts.slice(1), acts()[0]];

// One that stopped by itself is said as that, with Continue.
pulls = [Object.assign({}, pulls[0], { failed: true })];
await D.look();
out.failed = [C().querySelector('.dl-state').textContent, acts()[0]];
`)

	want(t, got, map[string]string{
		"unseen":  `0`,
		"none":    `[true,0]`,
		"coming":  `[false,"dl.title{\"name\":\"small\"}","64 %, dl.leftMany{\"n\":2}","64","64%",["pause:dl.pause","details:dl.details"]]`,
		"noTime":  `"64 %"`,
		"details": `["dl.model{\"name\":\"small\"} dl.bytes{\"done\":\"640.0 MB\",\"total\":\"1.0 GB\"} dl.whyNoTime","true"]`,
		"closed":  `false`,
		"paused":  `[["/api/models/pull/pause {\"name\":\"small\"}"],"dl.paused{\"n\":64}","continue:dl.continue",true]`,
		"again":   `[["/api/models/pull {\"name\":\"small\"}"],"pause:dl.pause"]`,
		"failed":  `["dl.failed{\"n\":64}","continue:dl.continue"]`,
	})
}

/*
 * Every word the new scripts say is in both languages, every profile has
 * its example, the page has what the scripts draw into, the scripts are
 * loaded in the order they need, and what hides is hidden by a rule.
 */
func TestTheFirstRunHasEveryWordAndElement(t *testing.T) {
	read := func(name string) string {
		raw, err := assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}

		return string(raw)
	}

	page, words, css := read("index.html"), read("js/i18n.js"), read("css/console.css")

	key := regexp.MustCompile(`'((?:first|pairq|pairp|dl|reach|prof|states|desk)\.[A-Za-z0-9.]+)'`)

	for _, name := range append([]string{"devices.js"}, firstRunScripts...) {
		for _, m := range key.FindAllStringSubmatch(read("js/"+name), -1) {
			if m[1] == "first.ex." {
				continue
			}

			if !strings.Contains(words, "'"+m[1]+"': [") {
				t.Errorf("%s says %s, which i18n.js does not have", name, m[1])
			}
		}
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="((?:first|pairq|dl)\.[A-Za-z0-9.]+)"`).FindAllStringSubmatch(page, -1) {
		if !strings.Contains(words, "'"+m[1]+"': [") {
			t.Errorf("the page says %s, which i18n.js does not have", m[1])
		}
	}

	var catalogue struct {
		Groups []struct {
			Profiles []struct {
				Key string `json:"key"`
			} `json:"profiles"`
		} `json:"groups"`
	}

	raw, err := os.ReadFile(filepath.Join("..", "profiles", "catalogue.json"))
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(raw, &catalogue); err != nil {
		t.Fatal(err)
	}

	profiles := 0

	for _, g := range catalogue.Groups {
		for _, p := range g.Profiles {
			profiles++

			if !strings.Contains(words, "'first.ex."+p.Key+"': [") {
				t.Errorf("the profile %s has no first task", p.Key)
			}
		}
	}

	if profiles != 30 {
		t.Errorf("%d profiles, and the first run was written for 30", profiles)
	}

	// The eight large ones are profiles that exist.
	for _, k := range regexp.MustCompile(`const FIRST = \[([^\]]+)\]`).FindStringSubmatch(read("js/profiles.js"))[1:] {
		for _, name := range strings.Split(k, ",") {
			name = strings.Trim(strings.TrimSpace(name), "'")

			if !strings.Contains(string(raw), `"key": "`+name+`"`) {
				t.Errorf("the first run shows %q, which is no profile", name)
			}
		}
	}

	for _, id := range []string{"fp-steps", "fp-title", "fp-lead", "fp-step-1", "fp-step-2", "fp-step-3", "fp-groups", "fp-none", "fp-search",
		"fp-all", "fp-count", "fp-gives", "fp-examples", "fp-phone", "fp-prep", "fp-go", "fp-later", "fp-lang-bg", "fp-lang-en",
		"pair-qr", "prefs-downloads"} {
		if !strings.Contains(page, `id="`+id+`"`) {
			t.Errorf("the page has no #%s", id)
		}
	}

	at := func(name string) int { return strings.Index(page, `<script src="/js/`+name+`"></script>`) }

	for _, pair := range [][2]string{{"i18n.js", "pairing.js"}, {"pairbox.js", "devices.js"}, {"pairbox.js", "firstrun.js"},
		{"downloads.js", "firstrun.js"}, {"firstrun.js", "profiles.js"}, {"downloads.js", "prefs.js"}, {"states.js", "firstrun.js"}} {
		if at(pair[0]) < 0 || at(pair[1]) < 0 || at(pair[0]) > at(pair[1]) {
			t.Errorf("%s must be loaded, and before %s", pair[0], pair[1])
		}
	}

	for _, rule := range []string{".fp-step[hidden]", ".fp-none[hidden]", ".fp-go[hidden], .fp-later[hidden]", ".fp-phone-said[hidden]",
		".pair-qr-box[hidden]", ".fp-prep[hidden], .prefs-downloads[hidden]", ".pairing-row[hidden]"} {
		if !strings.Contains(css, rule+" { display: none; }") {
			t.Errorf("nothing hides %s", rule)
		}
	}

	// Dark on white whatever the theme: the picture names its two colours
	// itself and takes none from the page.
	box := read("js/pairbox.js")

	if !strings.Contains(box, `'#ffffff'`) || !strings.Contains(box, `'#000000'`) || strings.Contains(box, "var(--") {
		t.Error("the pairing picture does not keep to black on white")
	}

	if !strings.Contains(css, ".pair-qr-frame { background: #ffffff;") {
		t.Error("the frame around the pairing picture is not white in every theme")
	}

	// The phone's page is longer than a phone and the page under it does
	// not scroll: it has to scroll by itself, or its last button is out of
	// reach.
	if !regexp.MustCompile(`\.pairing \{[^}]*height: 100%;[^}]*overflow-y: auto;`).MatchString(css) {
		t.Error("the phone's page cannot be scrolled to its last button")
	}

	// The phone's page claims on a press only, and never reads a camera.
	phone := read("js/pairing.js")

	if strings.Count(phone, "'/api/pair/claim'") != 1 || strings.Contains(phone, "getUserMedia") || strings.Contains(phone, "BarcodeDetector") {
		t.Error("the phone's page claims in more than one place, or reaches for the camera")
	}
}

/* ---------- what the review of be8c83b found ---------- */

// The question's own step when saving does not work (a page without the
// window's key, a settings file that cannot be written): the choice is
// not thrown away without a word, and "later" still lets the person out,
// for this sitting, with nothing saved.
func TestTheFirstStepHasAWayOutWhenSavingFails(t *testing.T) {
	got := runFirst(t, guidePage+`
answers['POST /api/profiles'] = () => ({ status: 403, body: { error: 'not here' } });
press(card('office'));
press(E('fp-go'));
await settle();
out.kept = [first.hidden, shellEl.inert, stepNow(), E('fp-said').hidden, pressed()];

press(E('fp-later'));
await settle();
out.out = [first.hidden, shellEl.inert, window.pnFirstRun.open()];

// Not asked again in this sitting, though nothing was saved.
window.dispatchEvent({ type: 'pn-extras' });
await settle();
out.again = [first.hidden, state.answered];
`)

	want(t, got, map[string]string{
		"kept":  `[false,true,"1:1",false,["office"]]`,
		"out":   `[true,false,false]`,
		"again": `[true,false]`,
	})
}

// "Show the pairing code" and then "later" before the program answered:
// the code that is on its way is still taken back, after it came.
func TestLeavingTheGuideTakesBackACodeThatWasStillOnItsWay(t *testing.T) {
	got := runFirst(t, guidePage+`
let paired = { devices: [], reach: 'here', code: '' };
let answerOffer = null;
const order = [];
answers['GET /api/paired'] = () => ({ body: paired });
answers['POST /api/pair/offer'] = () => new Promise((done) => { answerOffer = () => { order.push('offered'); paired = { devices: [], reach: 'here', code: 'ABC234', pairing: { door: 'open', links: [] } }; done({ body: {} }); }; });
answers['POST /api/pair/stop'] = () => { order.push('stopped'); return { body: { stopped: true } }; };
press(E('fp-later')); await settle();
press(E('fp-later')); await settle();
press(E('fp-phone-show')); await settle();
out.asked = posts.slice(1);
press(E('fp-later')); await settle();
out.gone = first.hidden;
answerOffer(); await settle();
out.order = order;
`)

	want(t, got, map[string]string{
		"asked": `["/api/pair/offer {\"can\":\"limited\"}"]`,
		"gone":  `true`,
		"order": `["offered","stopped"]`,
	})
}

// The network allowed, when the program could not do it at once: said as
// that, not as done.
func TestThePhoneStepSaysWhenTheNetworkWaitsForARestart(t *testing.T) {
	got := runFirst(t, guidePage+`
let paired = { devices: [], reach: 'here', code: '' };
answers['GET /api/paired'] = () => ({ body: paired });
answers['POST /api/pair/offer'] = () => { paired = Object.assign({}, paired, { code: 'ABC234', pairing: { door: 'open', links: [] } }); return { body: {} }; };
answers['POST /api/pair/stop'] = () => { paired = Object.assign({}, paired, { code: '', pairing: null }); return { body: {} }; };
answers['POST /api/reach'] = () => { paired = Object.assign({}, paired, { reach: 'network' }); return { body: { reach: 'network', now: false } }; };
press(E('fp-later')); await settle();
press(E('fp-later')); await settle();
press(E('fp-phone-show')); await settle();
paired = Object.assign({}, paired, { code: '', pairing: null, devices: [{ id: 'NEW', name: 'My phone' }] });
press(E('fp-phone-stop')); await settle();
press(E('fp-phone-reach')); await settle();
out.said = E('fp-phone').querySelector('.fp-phone-said').textContent;
`)

	want(t, got, map[string]string{"said": `"reach.saidNetwork"`})
}

// A card is not built again while nothing on it changed, and when it is,
// whoever was on one of its buttons with the keyboard stays there. A
// download that stopped can be put away.
func TestADownloadsCardKeepsItsPlaceAndCanBePutAway(t *testing.T) {
	got := runFirst(t, `
document.readyState = 'complete';
const box = h('div', { id: 'box', hidden: '' });
body.appendChild(box);
let pulls = [{ name: 'small', percent: 10, done: 100, total: 1000, paused: false, failed: false }];
answers['GET /api/pulls'] = () => ({ body: { pulls } });
answers['POST /api/models/pull/forget'] = () => { pulls = []; return { body: {} }; };
load('downloads.js');
const D = window.pnDownloads;
D.watch(() => box, () => true);
await D.look();
const C = () => box.querySelector('.dl-card');
const btn = (act) => C().querySelectorAll('button').find((b) => b.dataset.act === act);

const pause = btn('pause');
pause.focus();
await D.look();
out.same = [btn('pause') === pause, focused === pause];

pulls = [Object.assign({}, pulls[0], { percent: 20, done: 200 })];
await D.look();
out.moved = [C().querySelector('.dl-state').textContent, focused === btn('pause'), focused.isConnected];

// Only one that stopped has "Hide".
out.coming = C().querySelectorAll('button').map((b) => b.dataset.act);
pulls = [Object.assign({}, pulls[0], { paused: true })];
await D.look();
out.paused = C().querySelectorAll('button').map((b) => b.dataset.act + ':' + b.textContent);
press(btn('details'));
out.details = C().querySelector('.dl-details').textContent;
press(btn('hide'));
await settle();
out.hidden = [posts.slice(), box.hidden, box.children.length];
`)

	want(t, got, map[string]string{
		"same":    `[true,true]`,
		"moved":   `["20 %",true,true]`,
		"coming":  `["pause","details"]`,
		"paused":  `["continue:dl.continue","details:dl.details","hide:dl.hide"]`,
		"details": `"dl.model{\"name\":\"small\"} dl.bytes{\"done\":\"200 B\",\"total\":\"1.0 kB\"} dl.whyPaused dl.whyHide"`,
		"hidden":  `[["/api/models/pull/forget {\"name\":\"small\"}"],true,0]`,
	})
}

// Several addresses: each with the name of its connection, so the person
// can tell the Wi-Fi from a container's network.
func TestTheAddressesAreShownWithTheirConnection(t *testing.T) {
	got := runFirst(t, `
load('pairbox.js');
const box = h('div');
window.pnPairBox.draw(box, { code: 'ABC234', pairing: { door: 'open', links: [
    { address: 'https://192.168.1.4:8791', link: 'a', rows: ['1'], via: 'wlp2s0' },
    { address: 'https://172.17.0.1:8791', link: 'b', rows: ['1'], via: 'docker0' },
    { address: 'https://10.0.0.2:8791', link: 'c', rows: ['1'] }] } }, {});
out.labels = box.querySelectorAll('label').map((l) => l.textContent);
`)

	want(t, got, map[string]string{
		"labels": `["https://192.168.1.4:8791 (wlp2s0)","https://172.17.0.1:8791 (docker0)","https://10.0.0.2:8791"]`,
	})
}

// A phone that paired through this computer's own plain address is not
// told its connection is encrypted.
func TestThePhonePageSaysEncryptedOnlyWhenItIs(t *testing.T) {
	for protocol, sub := range map[string]string{"https:": "pairp.connectedSub", "http:": "pairp.connectedSubPlain"} {
		got := runFirst(t, strings.Replace(strings.Replace(phonePage, "HASH", "'#pair=ABC234'", 1), "protocol: 'https:'", "protocol: '"+protocol+"'", 1)+`
answers['POST /api/pair/claim'] = { body: { device: 'D1', name: 'p', can: 'limited', computer: 'desk', open: false } };
press(body.querySelector('.pairing-go'));
await settle();
out.sub = body.querySelectorAll('.pairing-row')[0].querySelector('.pairing-row-sub').dataset.i18n;
`)

		want(t, got, map[string]string{"sub": `"` + sub + `"`})
	}
}

// Words the review held against what the program does.
func TestTheWordsOfTheFirstRunSayWhatIsTrue(t *testing.T) {
	raw, err := assets.ReadFile("assets/js/i18n.js")
	if err != nil {
		t.Fatal(err)
	}

	words := string(raw)

	entry := func(key string) string {
		at := strings.Index(words, "'"+key+"': [")
		if at < 0 {
			t.Fatalf("no %s", key)
		}

		end := strings.Index(words[at:], "],\n")

		return words[at : at+end]
	}

	// The minutes are rounded, so they are said as about.
	for _, key := range []string{"pairq.leftMany", "pairq.leftOne"} {
		if e := entry(key); !strings.Contains(e, "about") || !strings.Contains(e, "около") {
			t.Errorf("%s gives a rounded time as exact: %s", key, e)
		}
	}

	// The search looks at the lines too, in both languages.
	if e := entry("first.none"); strings.Contains(e, "име") || strings.Contains(e, "name") {
		t.Errorf("first.none speaks of names only: %s", e)
	}

	// With the door shut the code works at this computer only, in both.
	if e := entry("pairq.doorShut"); !strings.Contains(e, "only") || !strings.Contains(e, "само") {
		t.Errorf("pairq.doorShut says different things in the two languages: %s", e)
	}
}

// Two presses on "Show the pairing code" ask for one code, and leaving
// before it came still takes it back: the second press does not stand in
// for the first.
func TestTwoPressesAskForOneCodeAndLeavingStillTakesItBack(t *testing.T) {
	got := runFirst(t, guidePage+`
let paired = { devices: [], reach: 'here', code: '' };
let answerOffer = null;
const order = [];
answers['GET /api/paired'] = () => ({ body: paired });
answers['POST /api/pair/offer'] = () => new Promise((done) => { answerOffer = () => { order.push('offered'); paired = { devices: [], reach: 'here', code: 'ABC234', pairing: { door: 'open', links: [] } }; done({ body: {} }); }; });
answers['POST /api/pair/stop'] = () => { order.push('stopped'); return { body: {} }; };
press(E('fp-later')); await settle();
press(E('fp-later')); await settle();
const show = E('fp-phone-show');
press(show); await settle();
press(show); await settle();
out.asked = posts.filter((p) => p.startsWith('/api/pair/offer')).length;
press(E('fp-later')); await settle();
answerOffer(); await settle();
out.order = order;
`)

	want(t, got, map[string]string{"asked": `1`, "order": `["offered","stopped"]`})
}
