package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/pro"
)

/*
 * The Pro card (pro.js). Its words exist in both languages, every reason the
 * server can give has its words, every element it draws into is on the page;
 * and in node, on the stand-in document of shell_page_test.go: a free card
 * with the three ways to pay and the key field, a key activated through its
 * route, an active card with no way to buy, a refusal said in Bulgarian,
 * removing without the internet offering to remove here anyway, and a
 * device elsewhere opening the checkout in its own browser with no key field.
 */

func TestTheProCardHasEveryWordAndElement(t *testing.T) {
	script, err := assets.ReadFile("assets/js/pro.js")
	if err != nil {
		t.Fatal(err)
	}

	routinesJS, _ := assets.ReadFile("assets/js/routines.js")
	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	page, _ := assets.ReadFile("assets/index.html")

	keys := map[string]bool{}

	for _, src := range [][]byte{script, routinesJS} {
		for _, m := range regexp.MustCompile(`'(pro\.[a-zA-Z.]*[a-zA-Z0-9])'`).FindAllStringSubmatch(string(src), -1) {
			if !strings.HasSuffix(m[1], ".") {
				keys[m[1]] = true
			}
		}
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="((?:pro|rt\.pro)[A-Za-z0-9.]*)"`).FindAllStringSubmatch(string(page), -1) {
		keys[m[1]] = true
	}

	// Every state, reason and way to pay the server can name.
	for _, c := range pro.Cycles() {
		keys["pro.cycle."+string(c)] = true
	}

	for _, why := range []string{pro.WhyStale, pro.WhyClock, pro.WhyExpired, pro.WhyDamaged, pro.WhyWrong} {
		keys["pro.why."+why] = true
	}

	refusals := []string{pro.WhyCancelled, pro.WhyRemoved, pro.WhyKey, pro.WhyExpired, pro.WhyProduct, pro.WhyRefused}
	for _, why := range refusals {
		keys["pro.ended."+why] = true
		keys["pro.err."+why] = true
	}

	for _, why := range []string{pro.WhyUsed, pro.WhyAlready, "offline", "hasKey", "noKey", "format", "browser", "what", "failed"} {
		keys["pro.err."+why] = true
	}

	for _, s := range []string{"free", "active", "lifetime", "offline", "elsewhere", "test"} {
		keys["pro.s."+s] = true
	}

	for key := range keys {
		line := regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'[^']+',\s*'[^']+'`)
		if !line.Match(i18n) {
			t.Errorf("i18n.js has no English and Bulgarian for %s", key)
		}
	}

	for _, m := range regexp.MustCompile(`el\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(string(script), -1) {
		if !strings.Contains(string(page), `id="`+m[1]+`"`) {
			t.Errorf("pro.js draws into #%s, which is not on the page", m[1])
		}
	}

	for _, want := range []string{
		`<script src="/js/pro.js"></script>`,
		`<section class="prefs-card prefs-pro" id="pro-card"`,
		`id="rt-pro-templates"`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %s", want)
		}
	}

	// No price is written into the program: the checkout says it.
	for _, price := range []string{"5,99", "5.99", "39 ", "99 €", "€"} {
		if strings.Contains(string(script), price) {
			t.Errorf("pro.js names a price (%q)", price)
		}
	}
}

func TestTheProCardDrawsEveryStateAndAnswersEachPress(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, _ := assets.ReadFile("assets/js/pro.js")
	os.WriteFile(filepath.Join(dir, "pro.js"), src, 0o644)

	page, _ := assets.ReadFile("assets/index.html")
	start := strings.Index(string(page), `<section class="prefs-card prefs-pro" id="pro-card"`)
	end := strings.Index(string(page)[start:], "</section>") + start

	var ids []string
	for _, m := range regexp.MustCompile(`id="([a-z0-9-]+)"`).FindAllStringSubmatch(string(page)[start:end], -1) {
		ids = append(ids, m[1])
	}

	idsJSON, _ := json.Marshal(ids)

	links, _ := json.Marshal([]map[string]string{
		{"cycle": "annual", "link": pro.CheckoutLink(pro.Annual)},
		{"cycle": "monthly", "link": pro.CheckoutLink(pro.Monthly)},
	})

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const code = fs.readFileSync(path.join(process.argv[2], 'pro.js'), 'utf8');
const byId = {};
const ids = `+string(idsJSON)+`;
const card = h('section', { id: 'pro-card' });
byId['pro-card'] = card;
for (const id of ids) { if (id === 'pro-card') continue; const e = h(/form$/.test(id) ? 'form' : (id === 'pro-key' ? 'input' : 'div'), { id }); byId[id] = e; card.appendChild(e); }
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.replaceChildren = function (...kids) { this.children = []; this.text = ''; for (const k of kids) this.appendChild(k); };
El.prototype.click = function () { if (!this.disabled) fire(this, 'click', { target: this }); };
El.prototype.scrollIntoView = function () {};
const nav = h('button', { class: 'nav-item', 'data-view': 'models' });
const body = h('body', {}, nav, card);
const document = { body, documentElement: h('html'), getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
const buy = `+string(links)+`;
const base = { buy, account: 'https' + '://users.freemius.com/', unlocks: ['templates'], here: true, features: [] };
let view = Object.assign({}, base, { pro: false, state: 'free' });
const posted = [];
const opened = [];
let answer = null; // what the next post is answered with
const reply = (status, body) => ({ ok: status < 400, status, json: async () => body });
const fetch = async (url, init) => {
    if (init && init.method === 'POST') {
        posted.push(url + ' ' + (init.body || ''));
        const a = answer || [200, view];
        answer = null;
        if (a[0] < 400) view = a[1].freed === undefined ? a[1] : view;
        return reply(a[0], a[1]);
    }
    if (url === '/api/pro') return reply(200, view);
    return reply(404, {});
};
const bgWords = JSON.parse(fs.readFileSync(path.join(process.argv[2], 'words.json'), 'utf8'));
let inWindow = true;
const window = { pnT: (k, v) => { let s = bgWords[k] || k; for (const [a, b] of Object.entries(v || {})) s = s.split('{' + a + '}').join(b); return s; }, pnLang: () => 'bg',
    pnDesk: { here: () => inWindow, refusedSaying: () => '' },
    open: (link) => opened.push(link),
    addEventListener() {} };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 8; i++) await tick(); };
const shown = (id) => !byId[id].hidden;
(async () => {
    new Function('window', 'document', 'fetch', code)(window, document, fetch);
    await settle();
    const out = {};
    out.free = { state: byId['pro-state'].textContent, buy: shown('pro-buy-box'), ways: byId['pro-buy'].querySelectorAll('button').map((b) => b.textContent),
        key: shown('pro-key-form'), manage: shown('pro-manage'), badge: shown('pro-badge'), away: shown('pro-away'),
        end: shown('pro-key-end'), endSays: byId['pro-key-end'].textContent };

    // Yearly opens the checkout through the server, in the window.
    byId['pro-buy'].querySelectorAll('button')[0].click();
    await settle();
    out.said = byId['pro-said'].textContent;

    // A key whose places are all taken: said in Bulgarian.
    byId['pro-key'].value = ' sk_ABCDEFGHIJKLMNOP ';
    answer = [409, { error: 'x', why: 'used', pro: view }];
    fire(byId['pro-key-form'], 'submit');
    await settle();
    out.used = byId['pro-said'].textContent;

    // Activated.
    const end = '2027-12-10T12:00:00Z';
    answer = [200, Object.assign({}, base, { pro: true, state: 'active', expires: end, key_end: 'MNOP', plan: 'pro', features: ['templates'] })];
    fire(byId['pro-key-form'], 'submit');
    await settle();
    out.active = { state: byId['pro-state'].textContent, buy: shown('pro-buy-box'), key: shown('pro-key-form'), manage: shown('pro-manage'),
        badge: shown('pro-badge'), said: byId['pro-said'].textContent, cleared: byId['pro-key'].value,
        end: shown('pro-key-end'), endSays: byId['pro-key-end'].textContent };

    // Remove without the internet: asks, then offers to remove here anyway.
    byId['pro-remove'].click();
    out.asks = shown('pro-remove-ask');
    answer = [502, { error: 'x', why: 'offline', pro: view }];
    byId['pro-remove-yes'].click();
    await settle();
    out.offline = { forget: shown('pro-forget'), what: byId['pro-remove-what'].textContent, said: byId['pro-said'].textContent };
    answer = [200, Object.assign({}, base, { pro: false, state: 'free', freed: false })];
    byId['pro-forget'].click();
    await settle();
    out.forgotten = byId['pro-said'].textContent;
    out.forgottenEnd = { end: shown('pro-key-end'), endSays: byId['pro-key-end'].textContent };

    // Lifetime, offline and paused cards.
    view = Object.assign({}, base, { pro: true, state: 'active', lifetime: true, key_end: 'MNOP' });
    await window.pnPro.load();
    out.lifetime = byId['pro-state'].textContent;
    view = Object.assign({}, base, { pro: true, state: 'offline', grace_until: '2027-01-24T12:00:00Z', key_end: 'MNOP' });
    await window.pnPro.load();
    out.offlineCard = byId['pro-state'].textContent;
    view = Object.assign({}, base, { pro: false, state: 'check', why: 'clock', key_end: 'MNOP' });
    await window.pnPro.load();
    out.clock = { state: byId['pro-state'].textContent, manage: shown('pro-manage'), key: shown('pro-key-form'), buy: shown('pro-buy-box'),
        end: shown('pro-key-end'), endSays: byId['pro-key-end'].textContent };
    // A key file that cannot be read and names no key: there is no end to show.
    view = Object.assign({}, base, { pro: false, state: 'check', why: 'damaged' });
    await window.pnPro.load();
    out.damaged = { end: shown('pro-key-end'), endSays: byId['pro-key-end'].textContent, key: shown('pro-key-form') };
    // The end of a key is drawn as text, whatever it holds.
    view = Object.assign({}, base, { pro: true, state: 'active', expires: end, key_end: '<b>x' });
    await window.pnPro.load();
    out.markup = { end: shown('pro-key-end'), endSays: byId['pro-key-end'].textContent, kids: byId['pro-key-end'].children.length };
    view = Object.assign({}, base, { pro: false, state: 'ended', why: 'cancelled', key_end: 'MNOP' });
    await window.pnPro.load();
    out.ended = { state: byId['pro-state'].textContent, key: shown('pro-key-form'), check: shown('pro-check'),
        end: shown('pro-key-end'), endSays: byId['pro-key-end'].textContent };

    // A device elsewhere: the checkout in its own browser, no key field.
    inWindow = false;
    view = Object.assign({}, base, { pro: false, state: 'free', here: false });
    await window.pnPro.load();
    const before = posted.length;
    byId['pro-buy'].querySelectorAll('button')[1].click();
    await settle();
    out.away = { key: shown('pro-key-form'), note: shown('pro-away'), posted: posted.length - before, opened,
        end: shown('pro-key-end'), endSays: byId['pro-key-end'].textContent };
    // And the same device where Pro is active: it is told which key, as the window is.
    view = Object.assign({}, base, { pro: true, state: 'active', expires: end, key_end: 'MNOP', here: false });
    await window.pnPro.load();
    out.awayActive = { end: shown('pro-key-end'), endSays: byId['pro-key-end'].textContent, manage: shown('pro-manage') };
    out.posted = posted;
    console.log(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`), 0o644)

	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	words := map[string]string{}

	for _, m := range regexp.MustCompile(`'(pro\.[A-Za-z0-9.]+)': \[\s*'[^']*',\s*'([^']*)'`).FindAllStringSubmatch(string(i18n), -1) {
		words[m[1]] = m[2]
	}

	raw, _ := json.Marshal(words)
	os.WriteFile(filepath.Join(dir, "words.json"), raw, 0o644)

	run, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, run)
	}

	type state struct {
		State, Said, What, Cleared    string
		Buy, Key, Manage, Badge, Away bool
		Forget, Check, Note           bool
		Ways, Opened                  []string
		Posted                        int

		// The line that says which key this is, by its end.
		End     bool
		EndSays string
		Kids    int
	}

	var out struct {
		Free, Active, Offline, Clock, Ended, Away state

		ForgottenEnd, Damaged, Markup, AwayActive state
		Said, Used, Forgotten, Lifetime           string
		OfflineCard                               string
		Asks                                      bool
		Posted                                    []string
	}

	if err := json.Unmarshal(run, &out); err != nil {
		t.Fatalf("%v\n%s", err, run)
	}

	expect := func(what string, ok bool, got any) {
		t.Helper()

		if !ok {
			t.Errorf("%s: %+v", what, got)
		}
	}

	expect("a free card", out.Free.State == words["pro.s.free"] && out.Free.Buy && out.Free.Key && !out.Free.Manage && !out.Free.Badge && !out.Free.Away &&
		strings.Join(out.Free.Ways, ",") == "Годишно,Месечно", out.Free)
	expect("the checkout opened", out.Said == words["pro.opened"], out.Said)
	expect("a used-up key said in Bulgarian", out.Used == words["pro.err.used"], out.Used)
	expect("an active card", strings.HasPrefix(out.Active.State, "Pro е активен. Абонаментът се подновява или изтича на 10 декември 2027") &&
		!out.Active.Buy && !out.Active.Key && out.Active.Manage && out.Active.Badge && out.Active.Said == words["pro.activated"] && out.Active.Cleared == "", out.Active)
	expect("Remove asks first", out.Asks, out.Asks)
	expect("offline removal offers to remove here", out.Offline.Forget && out.Offline.What == words["pro.removeOffline"] && out.Offline.Said == words["pro.err.offline"], out.Offline)
	expect("removed here only", out.Forgotten == words["pro.removedHere"], out.Forgotten)
	expect("lifetime", out.Lifetime == words["pro.s.lifetime"], out.Lifetime)
	expect("offline card", strings.Contains(out.OfflineCard, "до 24 януари 2027"), out.OfflineCard)
	// A Bulgarian date ends in „г.“ and the sentence after it must not add a second full
	// stop (the 1.6.0 release walk drew „17 декември 2027 г.. (тестов лиценз)“).
	expect("the active line ends with one full stop", strings.HasSuffix(out.Active.State, "10 декември 2027 г.") && !strings.Contains(out.Active.State, ".."), out.Active.State)
	expect("the offline line ends with one full stop", strings.HasSuffix(out.OfflineCard, "24 януари 2027 г.") && !strings.Contains(out.OfflineCard, ".."), out.OfflineCard)
	expect("a turned-back clock", out.Clock.State == words["pro.why.clock"] && out.Clock.Manage && !out.Clock.Key && out.Clock.Buy, out.Clock)
	expect("a refund", out.Ended.State == words["pro.ended.cancelled"] && out.Ended.Key && !out.Ended.Check, out.Ended)
	expect("a device elsewhere", !out.Away.Key && out.Away.Note && out.Away.Posted == 0 &&
		len(out.Away.Opened) == 1 && out.Away.Opened[0] == pro.CheckoutLink(pro.Monthly), out.Away)

	/*
	 * Which key this is, by its end and never the key (the head of pro.js
	 * always said so and nothing drew it): where a key is in force or
	 * needs a check, and nowhere else.
	 */
	const endOfKey = "Ключ, завършващ на MNOP"

	if words["pro.keyEnd"] != "Ключ, завършващ на {end}" {
		t.Errorf("the Bulgarian for the end of a key is %q", words["pro.keyEnd"])
	}

	expect("a free card names no key", !out.Free.End && out.Free.EndSays == "", out.Free)
	expect("an active card names its key by its end", out.Active.End && out.Active.EndSays == endOfKey, out.Active)
	expect("a key that needs a check is named by its end", out.Clock.End && out.Clock.EndSays == endOfKey, out.Clock)
	expect("a key that ended is named by its end", out.Ended.End && out.Ended.EndSays == endOfKey, out.Ended)
	expect("a removed key is named no more", !out.ForgottenEnd.End && out.ForgottenEnd.EndSays == "", out.ForgottenEnd)
	expect("a key file that names no key shows no end", !out.Damaged.End && out.Damaged.EndSays == "" && out.Damaged.Key, out.Damaged)
	expect("the end of a key is text", out.Markup.End && out.Markup.EndSays == "Ключ, завършващ на <b>x" && out.Markup.Kids == 0, out.Markup)
	expect("a device elsewhere with no key names none", !out.Away.End && out.Away.EndSays == "", out.Away)
	expect("a device elsewhere is told which key is active", out.AwayActive.End && out.AwayActive.EndSays == endOfKey && !out.AwayActive.Manage, out.AwayActive)

	posted := strings.Join(out.Posted, "\n")

	for _, want := range []string{
		`/api/pro/open {"what":"annual"}`,
		`/api/pro/activate {"key":"sk_ABCDEFGHIJKLMNOP"}`,
		`/api/pro/remove {"forget":false}`,
		`/api/pro/remove {"forget":true}`,
	} {
		if !strings.Contains(posted, want) {
			t.Errorf("not posted: %s\nposted:\n%s", want, posted)
		}
	}
}

// Pro is sold by the month or by the year. The page has no word for a
// licence without an end as a way to pay, and the documents that tell a
// buyer what there is name none either. The sentence for somebody who
// already holds such a licence stays: it is honoured.
func TestNoLicenceWithoutAnEndIsOffered(t *testing.T) {
	i18n, err := os.ReadFile("assets/js/i18n.js")
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(i18n), "'pro.cycle.lifetime'") {
		t.Error("i18n.js still has a button for a licence without an end")
	}

	if !strings.Contains(string(i18n), "'pro.s.lifetime'") {
		t.Error("i18n.js lost the sentence for a licence without an end that somebody holds")
	}

	for _, c := range pro.Cycles() {
		if !strings.Contains(string(i18n), "'pro.cycle."+string(c)+"'") {
			t.Errorf("i18n.js has no button for %s", c)
		}
	}

	for _, name := range []string{"README.md", "CHANGELOG.md", "docs/decisions/0010-pro-through-freemius.md"} {
		text, err := os.ReadFile(filepath.Join("..", "..", "..", "..", name))
		if err != nil {
			t.Fatal(err)
		}

		for _, line := range strings.Split(string(text), "\n") {
			low := strings.ToLower(line)
			if strings.Contains(low, "lifetime") && !strings.Contains(low, "not sold") && !strings.Contains(low, "honoured") {
				t.Errorf("%s offers a licence without an end: %s", name, strings.TrimSpace(line))
			}
		}
	}
}
