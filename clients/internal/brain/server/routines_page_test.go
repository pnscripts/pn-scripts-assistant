package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/routines"
)

/*
 * The Automatic tasks screen (interface 2.0, step 7; routines.js). Its words
 * exist in both languages, every problem the server can name has its words,
 * and every element it draws into is on the page; in node, on the small
 * stand-in document of shell_page_test.go: the routines with their schedule
 * in words, next run and switch; a run waiting with Approve going to the
 * approvals' own route for each card and See showing them; a caught up run
 * saying why; a template opening the form and saving through its id; and a
 * device elsewhere seeing no way to change anything.
 */

func TestTheRoutinesScreenHasEveryWordAndElement(t *testing.T) {
	script, err := assets.ReadFile("assets/js/routines.js")
	if err != nil {
		t.Fatal(err)
	}

	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	page, _ := assets.ReadFile("assets/index.html")

	keys := map[string]bool{}

	for _, m := range regexp.MustCompile(`'(rt\.[a-zA-Z.]*[a-zA-Z0-9])'`).FindAllStringSubmatch(string(script), -1) {
		keys[m[1]] = true
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="(rt\.[A-Za-z0-9.]+)"`).FindAllStringSubmatch(string(page), -1) {
		keys[m[1]] = true
	}

	for d := 0; d < 7; d++ {
		keys["rt.s.weekly"+string(rune('0'+d))] = true
	}

	for _, k := range routines.ProblemKeys() {
		keys["rt.err."+k] = true
	}

	keys["rt.err.gone"] = true

	for _, k := range routines.LateKeys() {
		keys["rt.late."+k] = true
	}

	for key := range keys {
		line := regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'[^']+',\s*'[^']+'`)
		if !line.Match(i18n) {
			t.Errorf("i18n.js has no English and Bulgarian for %s", key)
		}
	}

	for _, m := range regexp.MustCompile(`el\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(string(script), -1) {
		if !strings.Contains(string(page), `id="`+m[1]+`"`) {
			t.Errorf("routines.js draws into #%s, which is not on the page", m[1])
		}
	}

	for _, want := range []string{
		`<script src="/js/routines.js"></script>`,
		`<button type="button" class="nav-item" data-view="routines" id="nav-routines">`,
		`<section class="view view-routines" data-view="routines" hidden>`,
		`data-view="routines" data-i18n="nav2.routines"`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %s", want)
		}
	}

	// The room (work under way and its goals) keeps its way in, with its count.
	if !regexp.MustCompile(`(?s)id="nav-more".*data-view="room".*id="nav-room"`).Match(page) {
		t.Error("The room is not under More sections with its count")
	}
}

func TestTheRoutinesScreenDrawsAndAnswersEachPress(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, _ := assets.ReadFile("assets/js/routines.js")
	os.WriteFile(filepath.Join(dir, "routines.js"), src, 0o644)

	// Loaded before it, as on the page.
	before, _ := assets.ReadFile("assets/js/status.js")
	os.WriteFile(filepath.Join(dir, "status.js"), before, 0o644)

	page, _ := assets.ReadFile("assets/index.html")
	start := strings.Index(string(page), `<section class="view view-routines"`)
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
const code = fs.readFileSync(path.join(process.argv[2], 'routines.js'), 'utf8');
const first = fs.readFileSync(path.join(process.argv[2], 'status.js'), 'utf8');
const byId = {};
const rt = h('div', { class: 'rt' });
const section = h('section', { class: 'view', 'data-view': 'routines' }, rt);
for (const id of `+string(idsJSON)+`) { const e = h(/^rt-(list|runs|waiting)$/.test(id) ? 'ul' : (/form$/.test(id) ? 'form' : 'div'), { id }); byId[id] = e; rt.appendChild(e); }
byId['rt-form'].hidden = true;
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.replaceChildren = function (...kids) { this.children = []; this.text = ''; for (const k of kids) this.appendChild(k); };
El.prototype.click = function () { if (!this.disabled) fire(this, 'click', { target: this }); };
const body = h('body', {}, section);
const document = { body, documentElement: h('html'), getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
const now = new Date(2026, 11, 7, 12, 0);
const iso = (d) => d.toISOString();
const at = (days, hh, mm) => iso(new Date(2026, 11, 7 + days, hh, mm || 0));
let here = true;
const view = () => ({
    now: iso(now), here, most: 20, quiet: '22:00-07:00', heavy: { ask: true, learn: true, mail: false, backup: false },
    routines: [
        { id: 1, kind: 'mail', template: 'mail-summary', title: 'Сутрешен преглед на пощата', schedule: { repeat: 'daily', at: '08:00' }, on: true,
          what: 'A short count.', what_bg: 'Кратко обобщение. Нищо не се изпраща.', next: at(1, 8),
          last: { id: 11, state: 'done', due: at(0, 8), started: at(0, 8) } },
        { id: 2, kind: 'ask', title: 'Обобщение на фактурите', instruction: 'read', schedule: { repeat: 'weekly', days: [5], at: '16:00' }, on: true,
          what: 'read', what_bg: 'read', next: at(4, 22), quiet: true },
        { id: 3, kind: 'ask', title: 'Подреждане', instruction: 'x', schedule: { repeat: 'hours', every: 3, at: '08:00' }, on: false, what: 'x', what_bg: 'x' } ],
    runs: [
        { id: 12, routine_id: 2, title: 'Обобщение на фактурите', kind: 'ask', state: 'waiting', due: at(-3, 16), started: at(-3, 16), task_id: 5,
          waiting: [ { id: 41, tool: 'remind_me', summary: 'Remind', summary_bg: 'Напомняне', taken_back: 'yes' },
                     { id: 42, tool: 'remind_me', summary: 'Remind 2', summary_bg: 'Напомняне 2', taken_back: 'yes' } ] },
        { id: 11, routine_id: 1, title: 'Сутрешен преглед на пощата', kind: 'mail', state: 'done', due: at(0, 8), started: at(0, 8),
          result: '12 messages', result_bg: '12 писма', waiting: [] },
        { id: 10, routine_id: 1, title: 'Сутрешен преглед на пощата', kind: 'mail', state: 'done', late: 'off', due: at(-1, 8), started: at(-1, 9, 14),
          result: '3 messages', result_bg: '3 писма', waiting: [] } ],
    templates: [ { id: 'mail-summary', kind: 'mail', title: 'Morning mail summary', title_bg: 'Сутрешен преглед на пощата', schedule: { repeat: 'daily', at: '08:00' } },
                 { id: 'memory-backup', kind: 'backup', title: 'Back up', title_bg: 'Резервно копие на паметта всяка седмица', what_bg: 'Обновява копията.', schedule: { repeat: 'weekly', days: [0], at: '20:00' } } ],
});
const posted = [];
const reply = (status, body) => ({ ok: status < 400, status, json: async () => body });
const fetch = async (url, init) => {
    if (init && init.method === 'POST') { posted.push(url + ' ' + (init.body || '')); return reply(200, {}); }
    if (url === '/api/routines' && down) throw new Error('the program is not answering');
    if (url === '/api/routines') return reply(200, view());
    return reply(404, {});
};
const bgWords = JSON.parse(fs.readFileSync(path.join(process.argv[2], 'words.json'), 'utf8'));
const winListeners = {};
let down = false;
const counted = [];
const window = { pnCount: (view, n) => { if (!counted.includes(view + ':' + n)) counted.push(view + ':' + n); }, pnT: (k, v) => { let s = bgWords[k] || k; for (const [a, b] of Object.entries(v || {})) s = s.split('{' + a + '}').join(b); return s; }, pnLang: () => 'bg',
    addEventListener(type, fn) { (winListeners[type] = winListeners[type] || []).push(fn); },
    dispatchEvent(ev) { for (const fn of winListeners[ev.type] || []) fn(ev); } };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 8; i++) await tick(); };
global.Event = class { constructor(type) { this.type = type; } };
(async () => {
    new Function('window', 'document', 'fetch', 'localStorage', 'setInterval', first)(window, document, fetch, localStorage, () => 0);
    new Function('window', 'document', 'fetch', 'localStorage', code)(window, document, fetch, localStorage);
    const out = {};
    await window.pnRoutines.load();
    await settle();
    const rows = byId['rt-list'].querySelectorAll('li');
    out.rows = rows.map((r) => r.textContent);
    out.switches = rows.map((r) => r.querySelector('.rt-switch').getAttribute('aria-pressed'));
    out.count = byId['rt-count'].textContent;
    out.templates = byId['rt-templates'].querySelectorAll('button').map((b) => b.textContent);
    const runs = byId['rt-runs'].querySelectorAll('li.rt-run');
    out.runs = runs.map((r) => r.textContent);
    out.waitingOnPhone = byId['rt-waiting'].querySelectorAll('li.rt-run').length;
    // Two cards: Approve only once they can be read, after See.
    out.approveBeforeSee = runs[0].querySelectorAll('.day-btn-fill').length;
    runs[0].querySelector('.rt-see').click();
    await settle();
    out.seen = byId['rt-runs'].querySelectorAll('li.rt-run')[0].querySelectorAll('.rt-card').map((c) => c.textContent);
    byId['rt-runs'].querySelectorAll('li.rt-run')[0].querySelector('.day-btn-fill').click();
    await settle();
    out.said = byId['rt-said'].textContent;
    // Switching the first one off.
    byId['rt-list'].querySelectorAll('li')[0].querySelector('.rt-switch').click();
    await settle();
    // A template opens the form with its words, and saves through its id.
    byId['rt-templates'].querySelectorAll('button')[0].click();
    out.formOpen = !byId['rt-form'].hidden;
    out.formTitle = byId['rt-f-title'].value;
    out.wordsHidden = byId['rt-f-words-box'].hidden;
    out.daysShown = !byId['rt-f-days-box'].hidden;
    out.chosenDays = byId['rt-f-days'].querySelectorAll('button').filter((b) => b.getAttribute('aria-pressed') === 'true').map((b) => b.textContent);
    fire(byId['rt-form'], 'submit');
    await settle();
    // Remove asks once more before it goes.
    byId['rt-list'].querySelectorAll('li')[2].querySelector('.rt-change').click();
    byId['rt-f-delete'].click();
    await settle();
    out.deletePostedAtOnce = posted.some((p) => p.includes('/delete'));
    out.deleteAsks = byId['rt-f-said'].textContent;
    byId['rt-f-delete'].click();
    await settle();
    // A device elsewhere: nothing to change, the note instead.
    here = false;
    await window.pnRoutines.load();
    await settle();
    out.awayShown = !byId['rt-away'].hidden;
    out.awayNew = !!byId['rt-new'].disabled;
    out.awayChange = byId['rt-list'].querySelectorAll('.rt-change').length;
    out.awaySwitch = byId['rt-list'].querySelectorAll('.rt-switch').every((b) => b.disabled);
    out.posted = posted;
    // The phone's menu is told the runs that wait after each read; a read
    // for that alone says nothing on the screen when it fails.
    out.counted = counted;
    here = true;
    byId['rt-said'].textContent = '';
    down = true;
    await window.pnRoutines.load(true);
    out.quietSaid = byId['rt-said'].textContent;
    await window.pnRoutines.load();
    out.loudSaid = byId['rt-said'].textContent;
    console.log(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`), 0o644)

	// The page's Bulgarian, as pnT would give it.
	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	words := map[string]string{}

	for _, m := range regexp.MustCompile(`'((?:rt|cc|desk)\.[A-Za-z0-9.]+)': \[\s*'[^']*',\s*'([^']*)'`).FindAllStringSubmatch(string(i18n), -1) {
		words[m[1]] = m[2]
	}

	raw, _ := json.Marshal(words)
	os.WriteFile(filepath.Join(dir, "words.json"), raw, 0o644)

	run, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, run)
	}

	var out struct {
		Rows, Switches, Templates, Runs, Seen, Posted, ChosenDays []string
		Count, Said, FormTitle                                    string
		WaitingOnPhone, AwayChange, ApproveBeforeSee              int
		DeletePostedAtOnce                                        bool
		DeleteAsks                                                string
		FormOpen, WordsHidden, DaysShown                          bool
		AwayShown, AwayNew, AwaySwitch                            bool
		Counted                                                   []string
		QuietSaid, LoudSaid                                       string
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

	expect("the daily routine", len(out.Rows) == 3 && strings.Contains(out.Rows[0], "всеки ден · 08:00") &&
		strings.Contains(out.Rows[0], "следваща: утре 08:00") && strings.Contains(out.Rows[0], "Нищо не се изпраща"), out.Rows)
	expect("the weekly routine held for the quiet hours", len(out.Rows) == 3 && strings.Contains(out.Rows[1], "всеки петък · 16:00") &&
		strings.Contains(out.Rows[1], "в тихите часове"), out.Rows)
	expect("the routine switched off", len(out.Rows) == 3 && strings.Contains(out.Rows[2], "на 3 часа от 08:00") && strings.Contains(out.Rows[2], "изключена"), out.Rows)
	expect("the switches", strings.Join(out.Switches, ",") == "true,true,false", out.Switches)
	expect("the count", out.Count == "Задачи · включени: 2", out.Count)
	expect("templates in use are not offered again", len(out.Templates) == 1 && out.Templates[0] == "Резервно копие на паметта всяка седмица", out.Templates)
	expect("the waiting run", len(out.Runs) == 3 && strings.Contains(out.Runs[0], "чака вас") && strings.Contains(out.Runs[0], "иска одобрение за 2 стъпки"), out.Runs)
	expect("the done run", len(out.Runs) == 3 && strings.Contains(out.Runs[1], "готово") && strings.Contains(out.Runs[1], "Днес 08:00 · 12 писма"), out.Runs)
	expect("the caught up run", len(out.Runs) == 3 && strings.Contains(out.Runs[2], "наваксано") &&
		strings.Contains(out.Runs[2], "Вчера, пуснато в 09:14, защото компютърът беше изключен в 08:00"), out.Runs)
	expect("what waits comes first on a phone", out.WaitingOnPhone == 1, out.WaitingOnPhone)
	expect("See shows the cards", len(out.Seen) == 2 && strings.Contains(out.Seen[0], "Напомняне") && strings.Contains(out.Seen[0], "може да се върне"), out.Seen)
	expect("approved", out.Said == "Одобрено. Задачата продължава.", out.Said)
	expect("no Approve before the cards are seen", out.ApproveBeforeSee == 0, out.ApproveBeforeSee)
	expect("Remove asks once more", !out.DeletePostedAtOnce && strings.Contains(out.DeleteAsks, "Натиснете отново"), out.DeleteAsks)
	expect("the template's form", out.FormOpen && out.FormTitle == "Резервно копие на паметта всяка седмица" && out.WordsHidden && out.DaysShown &&
		strings.Join(out.ChosenDays, ",") == "нд", out)
	expect("a device elsewhere changes nothing", out.AwayShown && out.AwayNew && out.AwayChange == 0 && out.AwaySwitch, out)

	expect("the phone is told the runs that wait", strings.Join(out.Counted, ",") == "routines:1", out.Counted)
	expect("a failed read for the count says nothing on the screen", out.QuietSaid == "", out.QuietSaid)
	expect("a failed read of the screen says so", strings.Contains(out.LoudSaid, "not answering"), out.LoudSaid)

	posted := strings.Join(out.Posted, "\n")

	for _, want := range []string{
		"/api/approvals/41/approve", "/api/approvals/42/approve",
		`/api/routines/1/on {"on":false}`,
		`/api/routines/3/delete`,
		`/api/routines/new {"title":"Резервно копие на паметта всяка седмица","instruction":"","schedule":{"repeat":"weekly","at":"20:00","days":[0]},"lang":"bg","template":"memory-backup"}`,
	} {
		if !strings.Contains(posted, want) {
			t.Errorf("not posted: %s\nposted:\n%s", want, posted)
		}
	}
}
