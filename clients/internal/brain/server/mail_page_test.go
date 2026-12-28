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
 * The Mail screen (interface 2.0, step 5; maildesk.js). Its words exist in
 * both languages and every element it draws into is on the page; in node,
 * on the small stand-in document of shell_page_test.go: the four filters
 * with their counts, "draft ready" beside the messages answered, the draft
 * of the first one with the last look, "Attach a file" first when a file is
 * missing and Send first when it is not, Send only on a second press, a
 * suspicious message with Move to spam from a mail server and without it
 * from Thunderbird, and its reasons in the page's language.
 */

func TestTheMailScreenHasEveryWordAndElement(t *testing.T) {
	script, err := assets.ReadFile("assets/js/maildesk.js")
	if err != nil {
		t.Fatal(err)
	}

	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	page, _ := assets.ReadFile("assets/index.html")

	keys := map[string]bool{}

	for _, m := range regexp.MustCompile(`'(mail\.[a-zA-Z0-9._]*[a-zA-Z0-9])'`).FindAllStringSubmatch(string(script), -1) {
		keys[m[1]] = true
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="(mail\.[A-Za-z0-9.]+)"`).FindAllStringSubmatch(string(page), -1) {
		keys[m[1]] = true
	}

	// The keys the script builds from a name.
	for _, g := range []string{"reply", "people", "bulk", "suspicious"} {
		keys["mail.f."+g] = true
		keys["mail.e."+g] = true
	}

	for _, k := range []string{"total", "reply", "allDrafted", "drafted", "people", "bulk", "suspicious"} {
		keys["mail.s."+k+"1"] = true
		keys["mail.s."+k+"N"] = true
	}

	for _, k := range []string{"repeats", "placeholder", "visible"} {
		keys["mail.c."+k] = true
		keys["mail.c."+k+".no"] = true
	}

	for _, k := range []string{"slip", "machine_voice", "wrong_weekday"} {
		keys["mail.c."+k+".no"] = true
	}

	for _, k := range []string{"mail.p24", "mail.p72", "mail.p168", "mail.attached1", "mail.attachedN",
		"mail.st.ready", "mail.st.failed", "mail.st.unsure", "mail.unsure", "mail.sendAgain", "mail.notArrived", "mail.st.sending", "mail.st.sent"} {
		keys[k] = true
	}

	has := func(key string) bool {
		return regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'[^']+',\s*'[^']+'`).Match(i18n)
	}

	for key := range keys {
		// A name the script counts with: its two forms (plural).
		if !has(key) && has(key+"1") && has(key+"N") {
			continue
		}

		line := regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'[^']+',\s*'[^']+'`)
		if !line.Match(i18n) {
			t.Errorf("i18n.js has no English and Bulgarian for %s", key)
		}
	}

	for _, m := range regexp.MustCompile(`el\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(string(script), -1) {
		if !strings.Contains(string(page), `id="`+m[1]+`"`) && !strings.Contains(string(script), `.id = '`+m[1]+`'`) && !strings.Contains(string(script), `field('`+m[1]+`'`) && m[1] != "input" {
			t.Errorf("maildesk.js draws into #%s, which is not on the page", m[1])
		}
	}

	for _, want := range []string{
		`<script src="/js/maildesk.js"></script>`,
		`<button type="button" class="nav-item" data-view="mail">`,
		`<section class="view view-mail" data-view="mail" hidden>`,
		`data-i18n="mail.nothingSent"`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

func TestTheMailScreenDrawsTheMailAndAsksTwiceToSend(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, err := assets.ReadFile("assets/js/maildesk.js")
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(dir, "maildesk.js"), src, 0o644)

	page, _ := assets.ReadFile("assets/index.html")
	start := strings.Index(string(page), `<section class="view view-mail"`)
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
const code = fs.readFileSync(path.join(process.argv[2], 'maildesk.js'), 'utf8');
const byId = {};
const mail = h('div', { class: 'mail' });
const section = h('section', { class: 'view', 'data-view': 'mail' }, mail);
for (const id of `+string(idsJSON)+`) { const e = h(/^mail-(list|done|others)$/.test(id) ? 'ul' : (id === 'mail-hours' ? 'select' : 'div'), { id }); byId[id] = e; mail.appendChild(e); }
for (const g of ['reply', 'people', 'bulk', 'suspicious']) byId['mail-filters'].appendChild(byId['mail-f-' + g] = h('button', { 'data-group': g, id: 'mail-f-' + g }));
byId['mail-hours'].value = '24';
const navMail = h('button', { class: 'nav-item', 'data-view': 'mail' });
const navCount = h('span', { id: 'nav-mail' }); byId['nav-mail'] = navCount;
Object.defineProperty(El.prototype, 'id', { get() { return this.attrs.id || ''; }, set(v) { this.attrs.id = String(v); } });
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.replaceChildren = function (...kids) { this.children = []; this.text = ''; for (const k of kids) this.appendChild(k); };
El.prototype.click = function () { fire(this, 'click', { target: this }); };
const body = h('body', {}, section, navMail);
const document = { body, documentElement: h('html'), getElementById: (id) => byId[id] || body.querySelector('#' + id), createTextNode: (t) => { const e = h('span'); e.text = t; return e; },
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
const now = Date.now();
const iso = (mins) => new Date(now - mins * 6e4).toISOString();
let source = 'server';
let nobox = false;
const digest = () => nobox ? { none: true } : ({ source, hours: 24, checked_at: new Date(now).toISOString(), digest: {
    total: 6, unseen: 4,
    needs_reply: [ { ref: 'imap:INBOX:9', key: 'k-inv', from: 'Office Supply <office@supply.example>', subject: 'Invoice for December', when: iso(30), seen: true },
                   { ref: 'imap:INBOX:8', key: 'k-quote', from: 'Ivan Ltd <sales@ivan.example>', subject: 'Request for a quote', when: iso(90) } ],
    from_people: [ { ref: 'imap:INBOX:7', key: 'k-elena', from: 'Elena <elena@example.com>', subject: 'The book', when: iso(120) } ],
    bulk: [ { ref: 'imap:INBOX:6', key: 'k-news', from: 'News <n@example.com>', subject: 'Weekly', when: iso(200), bulk: true } ],
    suspicious: [ { ref: 'imap:INBOX:5', key: 'k-bank', from: '"PayPal" <service@paypa1-secure.example>', subject: 'Confirm your account', when: iso(300),
        flags: ['the sender calls itself paypal but writes from paypa1-secure.example'], flags_bg: ['подателят се представя като paypal, а пише от paypa1-secure.example'] },
                  { ref: 'imap:INBOX:4', key: 'k-bank2', from: 'x@bad.example', subject: 'Win', when: iso(400), flags: ['urgency'], flags_bg: ['натиск'] } ] },
    drafted: { 'k-inv': { id: 11, status: 'waiting' }, 'k-quote': { id: 12, status: 'sent' } } });
const missing = { lines: [ { key: 'repeats', ok: true }, { key: 'placeholder', ok: true }, { key: 'visible', ok: true }, { key: 'attachment', ok: false, found: ['Attached'] } ], missing_file: true, blocking: false };
const fine = { lines: [ { key: 'repeats', ok: true }, { key: 'placeholder', ok: true }, { key: 'visible', ok: true }, { key: 'attachment', ok: true, found: ['order.pdf'] } ], missing_file: false, blocking: false };
let files = [];
let office = null;
let status = 'waiting';
let note = '';
const drafts = () => ({ can_send: true, morning: false, done: [], waiting: [
    { id: 11, to: 'office@supply.example', subject: 'Re: Invoice for December', body: 'Attached is the confirmation.', status, note, files, office, check: files.length ? fine : missing } ] });
const posted = [];
const reads = [];
const reply = (status, body) => ({ ok: status < 400, status, json: async () => body });
const fetch = async (url, init) => {
    if (init && init.method === 'POST') { posted.push(url); if (office && url.startsWith('/api/mail/send/')) return reply(200, { waits: { status: 'pending', office } });
        if (url === '/api/mail/check') return reply(200, fine);
        return reply(200, url === '/api/mail/junk' ? { folder: 'Junk' } : {}); }
    reads.push([url, !!init]);
    if (url.startsWith('/api/mail/digest')) return reply(200, digest());
    if (url.startsWith('/api/mail/drafts')) return reply(200, drafts());
    if (url.startsWith('/api/mail/headers')) return reply(200, { headers: 'From: x\nReceived: from evil' });
    return reply(404, {});
};
let lang = 'en';
const winListeners = {};
const window = { pnT: (k, v) => k + (v ? JSON.stringify(v) : ''), pnLang: () => lang,
    pnDesk: { read: () => ({ headers: { 'X-PN-Desk': 'k' } }), refused: () => false },
    addEventListener(type, fn) { (winListeners[type] = winListeners[type] || []).push(fn); },
    dispatchEvent(ev) { for (const fn of winListeners[ev.type] || []) fn(ev); } };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 10; i++) await tick(); };
global.Event = class { constructor(type) { this.type = type; } };
(async () => {
    new Function('window', 'document', 'fetch', code)(window, document, fetch);
    const out = {};
    await window.pnMail.load();
    await settle();
    out.filters = ['reply', 'people', 'bulk', 'suspicious'].map((g) => byId['mail-f-' + g].textContent + '|' + byId['mail-f-' + g].getAttribute('aria-pressed'));
    out.rows = byId['mail-list'].querySelectorAll('li').map((r) => r.textContent);
    out.current = byId['mail-list'].querySelectorAll('button').map((b) => b.getAttribute('aria-current'));
    out.summary = byId['mail-summary-text'].textContent;
    out.readsWithKey = reads.every(([, withKey]) => withKey);
    out.count = navCount.textContent;
    const acts = () => byId['mail-draft'].querySelectorAll('button').filter((b) => b.getAttribute('data-act')).map((b) => b.getAttribute('data-act') + ':' + b.className);
    out.actsMissing = acts();
    out.check = byId['mail-draft'].querySelector('.mail-check').textContent;
    out.suspects = byId['mail-suspects'].textContent;
    out.spamButtons = byId['mail-suspects'].querySelectorAll('button').map((b) => b.textContent);
    // Send: the first press only arms it.
    const send = () => byId['mail-draft'].querySelectorAll('button').find((b) => b.getAttribute('data-act') === 'send');
    send().click();
    await settle();
    out.afterOne = posted.slice();
    out.armed = send().textContent;
    send().click();
    await settle();
    out.afterTwo = posted.slice();
    // In an office that wants sending approved: said, Send off, and on
    // again when the words are others.
    window.pnOffice = { sent: (inv) => 'asked ' + inv.office.waits_for, line: (d) => (d.office ? 'waits for ' + d.office.waits_for : '') };
    office = { state: 'waiting', waits_for: 'Ann', written: true };
    send().click();
    send().click();
    await settle();
    out.asked = byId['mail-said'].textContent;
    out.waits = document.getElementById('mail-draft-said').textContent + '|' + send().disabled;
    document.getElementById('mail-body').value = 'Other words.';
    fire(document.getElementById('mail-body'), 'input', {});
    await new Promise((r) => setTimeout(r, 700));
    await settle();
    out.changed = document.getElementById('mail-draft-said').textContent + '|' + send().disabled;
    document.getElementById('mail-body').value = 'Attached is the confirmation.';
    office = null;
    posted.length = 0;
    // With the file: Send first.
    files = [ { id: 3, name: 'order.pdf', size: 2048 } ];
    await window.pnMail.load();
    await settle();
    out.actsFine = acts();
    out.files = byId['mail-draft'].querySelector('.mail-files').textContent;
    // One the mail server never confirmed: said so, and asked about again.
    status = 'unconfirmed';
    await window.pnMail.load();
    await settle();
    out.unsure = byId['mail-draft'].textContent;
    const before = posted.length;
    send().click();
    await settle();
    out.unsureOne = posted.length - before;
    out.unsureArmed = send().textContent;
    send().click();
    await settle();
    out.unsureTwo = posted.splice(before);
    // A later try that surely did not go: both are told, and Send still asks.
    note = 'no answer\nconnection refused';
    await window.pnMail.load();
    await settle();
    out.unsureBoth = byId['mail-draft'].textContent;
    byId['mail-draft'].querySelectorAll('button').find((b) => b.textContent === 'mail.notArrived').click();
    await settle();
    out.unsureGone = posted.splice(before);
    note = '';
    status = 'waiting';
    await window.pnMail.load();
    await settle();
    // The headers of the suspicious one, then Move to spam.
    byId['mail-suspects'].querySelectorAll('button').find((b) => b.textContent === 'mail.headers').click();
    await settle();
    out.headers = byId['mail-suspects'].querySelector('.mail-headers').textContent;
    byId['mail-suspects'].querySelectorAll('button').find((b) => b.textContent === 'mail.toSpam').click();
    await settle();
    out.said = byId['mail-said'].textContent;
    // A message without a draft offers one; one answered says so.
    byId['mail-f-people'].click();
    byId['mail-list'].querySelectorAll('button')[0].click();
    out.nodraft = byId['mail-nodraft'].textContent;
    byId['mail-f-reply'].click();
    byId['mail-list'].querySelectorAll('button')[1].click();
    out.answered = byId['mail-nodraft'].textContent;
    // From Thunderbird: no Move to spam, and why; reasons in Bulgarian.
    source = 'thunderbird';
    lang = 'bg';
    await window.pnMail.load();
    await settle();
    byId['mail-f-suspicious'].click();
    out.local = byId['mail-suspects'].textContent;
    out.localButtons = byId['mail-suspects'].querySelectorAll('button').map((b) => b.textContent);
    out.posted = posted;
    // Before any mailbox: the way to set one up, not only words about it.
    out.setupHiddenWithMail = byId['mail-setup'].hidden;
    nobox = true;
    await window.pnMail.load();
    await settle();
    out.noneSaid = byId['mail-empty'].textContent;
    out.setupShown = !byId['mail-setup'].hidden;
    process.stdout.write(JSON.stringify(out));
    process.exit(0);
})().catch((e) => { process.stdout.write(JSON.stringify({ error: String(e.stack) })); });
`), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	var got struct {
		Error        string   `json:"error"`
		Filters      []string `json:"filters"`
		Rows         []string `json:"rows"`
		Current      []any    `json:"current"`
		Summary      string   `json:"summary"`
		ReadsWithKey bool     `json:"readsWithKey"`
		Count        string   `json:"count"`
		ActsMissing  []string `json:"actsMissing"`
		Check        string   `json:"check"`
		Suspects     string   `json:"suspects"`
		SpamButtons  []string `json:"spamButtons"`
		AfterOne     []string `json:"afterOne"`
		Armed        string   `json:"armed"`
		AfterTwo     []string `json:"afterTwo"`
		ActsFine     []string `json:"actsFine"`
		Files        string   `json:"files"`
		Headers      string   `json:"headers"`
		Said         string   `json:"said"`
		Nodraft      string   `json:"nodraft"`
		Answered     string   `json:"answered"`
		Local        string   `json:"local"`
		LocalButtons []string `json:"localButtons"`
		Posted       []string `json:"posted"`
		SetupHidden  bool     `json:"setupHiddenWithMail"`
		NoneSaid     string   `json:"noneSaid"`
		SetupShown   bool     `json:"setupShown"`
		SetupGoes    string   `json:"-"`
		Asked        string   `json:"asked"`
		Waits        string   `json:"waits"`
		Changed      string   `json:"changed"`
		Unsure       string   `json:"unsure"`
		UnsureOne    int      `json:"unsureOne"`
		UnsureArmed  string   `json:"unsureArmed"`
		UnsureTwo    []string `json:"unsureTwo"`
		UnsureBoth   string   `json:"unsureBoth"`
		UnsureGone   []string `json:"unsureGone"`
	}

	if err := json.Unmarshal(raw, &got); err != nil || got.Error != "" {
		t.Fatalf("%v %s %s", err, got.Error, raw)
	}

	if strings.Join(got.Filters, ",") != `mail.f.reply{"n":2}|true,mail.f.people{"n":1}|false,mail.f.bulk{"n":1}|false,mail.f.suspicious{"n":2}|false` {
		t.Errorf("filters %v", got.Filters)
	}

	if len(got.Rows) != 2 || !strings.Contains(got.Rows[0], "mail.st.ready") || !strings.Contains(got.Rows[1], "mail.st.sent") {
		t.Errorf("rows %v", got.Rows)
	}

	if len(got.Current) != 2 || got.Current[0] != "true" || got.Current[1] != nil {
		t.Errorf("the row of the draft shown is not marked: %v", got.Current)
	}

	if !strings.Contains(got.Summary, "mail.s.totalN") || !strings.Contains(got.Summary, `mail.s.drafted1`) || !strings.Contains(got.Summary, "mail.and") {
		t.Errorf("summary %q", got.Summary)
	}

	if !got.ReadsWithKey || got.Count != "1" {
		t.Errorf("reads with the window's key %v, count %q", got.ReadsWithKey, got.Count)
	}

	if strings.Join(got.ActsMissing, ",") != "attach:mail-btn mail-btn-fill,send:mail-btn mail-btn-main,discard:mail-btn mail-btn-link" {
		t.Errorf("a missing file: %v", got.ActsMissing)
	}

	if !strings.Contains(got.Check, `mail.c.missing{"word":"attached"}`) || !strings.Contains(got.Check, "mail.c.repeats") {
		t.Errorf("check %q", got.Check)
	}

	if !strings.Contains(got.Suspects, "The sender calls itself paypal") || !strings.Contains(got.Suspects, `mail.moreSuspects{"n":1}`) {
		t.Errorf("suspects %q", got.Suspects)
	}

	if len(got.AfterOne) != 0 || got.Armed != "mail.sendSure" {
		t.Errorf("one press sent something: %v (%q)", got.AfterOne, got.Armed)
	}

	if !strings.Contains(got.Unsure, "mail.unsure") || strings.Contains(got.Unsure, "mail.failedNote") || got.UnsureOne != 0 ||
		got.UnsureArmed != "mail.sendAgain" || strings.Join(got.UnsureTwo, ",") != "/api/mail/send/11?again=yes" {
		t.Errorf("an unconfirmed one: %q %d %q %v", got.Unsure, got.UnsureOne, got.UnsureArmed, got.UnsureTwo)
	}

	if !strings.Contains(got.UnsureBoth, "mail.unsure mail.failedNote") || strings.Join(got.UnsureGone, ",") != "/api/mail/drafts/11/notarrived" {
		t.Errorf("after a later try: %q %v", got.UnsureBoth, got.UnsureGone)
	}

	if len(got.AfterTwo) != 1 || got.AfterTwo[0] != "/api/mail/send/11" {
		t.Errorf("two presses: %v", got.AfterTwo)
	}

	if got.Asked != "asked Ann" || got.Waits != "waits for Ann|true" || got.Changed != "|false" {
		t.Errorf("in an office: asked %q, waiting %q, changed %q", got.Asked, got.Waits, got.Changed)
	}

	if strings.Join(got.ActsFine, ",") != "send:mail-btn mail-btn-fill,attach:mail-btn mail-btn-main,discard:mail-btn mail-btn-link" {
		t.Errorf("with the file: %v", got.ActsFine)
	}

	if !strings.Contains(got.Files, "order.pdf") || !strings.Contains(got.Headers, "Received: from evil") {
		t.Errorf("files %q headers %q", got.Files, got.Headers)
	}

	if got.Said != `mail.moved{"folder":"Junk"}` {
		t.Errorf("said %q", got.Said)
	}

	if !strings.Contains(got.Nodraft, "mail.noDraftFor") || !strings.Contains(got.Nodraft, "mail.draftIt") ||
		!strings.Contains(got.Answered, "mail.wasAnswered") || strings.Contains(got.Answered, "mail.draftIt") {
		t.Errorf("no draft %q, answered %q", got.Nodraft, got.Answered)
	}

	if !strings.Contains(got.Local, "mail.junkLocal") || !strings.Contains(got.Local, "Подателят се представя като paypal") {
		t.Errorf("Thunderbird %q", got.Local)
	}

	for _, b := range got.LocalButtons {
		if b == "mail.toSpam" {
			t.Errorf("Move to spam offered for Thunderbird's mail: %v", got.LocalButtons)
		}
	}

	// No mailbox: the line, and the button to Settings beside it (audit
	// 15.12.2026: every empty place has a next step), hidden while mail is read.
	page, _ = assets.ReadFile("assets/index.html")
	if m := regexp.MustCompile(`id="mail-setup" data-view="([a-z]+)"`).FindSubmatch(page); m != nil {
		got.SetupGoes = string(m[1])
	}

	if got.NoneSaid != "mail.none" || !got.SetupShown || got.SetupGoes != "models" || !got.SetupHidden {
		t.Errorf("no mailbox: said %q, the way to Settings shown %v (going to %q), hidden with mail %v",
			got.NoneSaid, got.SetupShown, got.SetupGoes, got.SetupHidden)
	}
}
