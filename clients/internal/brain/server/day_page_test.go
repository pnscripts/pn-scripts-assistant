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
 * The Day screen (interface 2.0, step 4; day.js). Its words exist in both
 * languages and every element it draws into is on the page; in node, on
 * the small stand-in document of shell_page_test.go: today in the server's
 * order with Done only on a reminder still owed and Snooze on every
 * reminder of today, the next days without buttons, a waiting calendar
 * write answered through the approvals' own route, a calendar hidden on
 * this device leaving the day, the note on asking taken from the server,
 * a task ticked and a new one added, and a new reminder sent as typed.
 */

func TestTheDayScreenHasEveryWordAndElement(t *testing.T) {
	script, err := assets.ReadFile("assets/js/day.js")
	if err != nil {
		t.Fatal(err)
	}

	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	page, _ := assets.ReadFile("assets/index.html")

	keys := map[string]bool{}

	for _, m := range regexp.MustCompile(`T\('([a-z0-9.]+[A-Za-z0-9])'`).FindAllStringSubmatch(string(script), -1) {
		keys[m[1]] = true
	}

	for _, m := range regexp.MustCompile(`'(day\.[a-zA-Z.]*[a-zA-Z])'`).FindAllStringSubmatch(string(script), -1) {
		keys[m[1]] = true
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="(day\.[A-Za-z0-9.]+)"`).FindAllStringSubmatch(string(page), -1) {
		keys[m[1]] = true
	}

	for key := range keys {
		line := regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'[^']+',\s*'[^']+'`)
		if !line.Match(i18n) {
			t.Errorf("i18n.js has no English and Bulgarian for %s", key)
		}
	}

	for _, m := range regexp.MustCompile(`el\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(string(script), -1) {
		if !strings.Contains(string(page), `id="`+m[1]+`"`) {
			t.Errorf("day.js draws into #%s, which is not on the page", m[1])
		}
	}

	for _, want := range []string{
		`<script src="/js/day.js"></script>`,
		`<button type="button" class="nav-item" data-view="day">`,
		`class="tab-item" data-view="day"`,
		`<section class="view view-day" data-view="day" hidden>`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %s", want)
		}
	}

	// The jobs it works through keep their way in, with their count.
	if !regexp.MustCompile(`(?s)id="nav-more".*data-view="tasks".*id="nav-tasks"`).Match(page) {
		t.Error("Tasks (the jobs) are not under More sections with their count")
	}
}

func TestTheDayScreenDrawsTheDayAndAnswersEachPress(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, err := assets.ReadFile("assets/js/day.js")
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(dir, "day.js"), src, 0o644)

	page, _ := assets.ReadFile("assets/index.html")
	start := strings.Index(string(page), `<section class="view view-day"`)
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
const code = fs.readFileSync(path.join(process.argv[2], 'day.js'), 'utf8');
const byId = {};
const day = h('div', { class: 'day' });
const section = h('section', { class: 'view', 'data-view': 'day' }, day);
for (const id of `+string(idsJSON)+`) { const e = h(/^day-(today|next|todos|cals|missing-list)$/.test(id) ? 'ul' : (/form$/.test(id) ? 'form' : 'div'), { id }); byId[id] = e; day.appendChild(e); }
byId['day-new-form'].hidden = true; byId['day-cal-form'].hidden = true;
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.replaceChildren = function (...kids) { this.children = []; this.text = ''; for (const k of kids) this.appendChild(k); };
El.prototype.click = function () { fire(this, 'click', { target: this }); };
const body = h('body', {}, section);
const document = { body, documentElement: h('html'), getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
const midnight = new Date(); midnight.setHours(0, 0, 0, 0);
const t = (days, h, m) => new Date(midnight.getTime() + days * 864e5 + (h * 60 + (m || 0)) * 6e4).toISOString();
const view = (asks, diaryHidden) => ({
    now: t(0, 12), online_set_up: true, online_url: 'https://cal.example.invalid/work/', online_user: 'anna',
    today: [
        { kind: 'todo', at: t(0, 0), all_day: true, what: 'Renew the domain', id: 3, list: 'to do', late: true, due: t(-2, 0) },
        { kind: 'diary', at: t(0, 9, 30), ends: t(0, 10), what: 'Week review', id: 1 },
        { kind: 'reminder', at: new Date(Date.now() - 6e4).toISOString(), what: 'Invoices to the accountant', id: 7 },
        { kind: 'reminder', at: t(0, 8), what: 'Water the plants', id: 8, said_at: t(0, 8) },
        { kind: 'online', at: t(0, 16, 30), ends: t(0, 16, 50), what: 'Call with Hosting Plus', calendar: 'Work' },
        { kind: 'automatic', at: t(0, 12), what: 'Invoice summary', id: 2 },
        { kind: 'diary', at: t(-1, 22), ends: t(0, 2), what: 'Night shift', id: 6, began: true } ],
    next: [ { kind: 'reminder', at: t(2, 10), what: 'Pay Ivan Ltd', id: 9 } ],
    todos: [ { id: 3, list: 'to do', text: 'Renew the domain', due: t(-2, 0) }, { id: 4, list: 'work', text: 'Prepare the offer' },
             { id: 5, list: 'to do', text: 'Scan the contract', done_at: t(0, 10, 12) } ],
    calendars: [ { kind: 'diary', writes: asks === 'mixed' ? 'free' : asks }, { kind: 'online', name: 'Work', adds: true, writes: asks === 'mixed' ? 'ask' : asks, read_at: new Date(Date.now() - 3 * 6e4).toISOString() } ],
    waiting: [ { id: 31, tool: 'write_calendar', summary: 'Put in your online calendar: Meeting', summary_bg: 'Записване в онлайн календара: Среща', taken_back: 'no' } ],
});
let asks = 'ask';
const got = [];
const posted = [];
const reply = (status, body) => ({ ok: status < 400, status, json: async () => body });
const fetch = async (url, init) => {
    if (init && init.method === 'POST') {
        posted.push(url + ' ' + (init.body || ''));
        if (url.endsWith('/snooze')) return reply(200, { id: 7, at: t(0, 12, 0) });
        if (url === '/api/day/reminders') return reply(200, { id: 10, at: t(1, 9) });
        return reply(200, {});
    }
    got.push(url);
    if (down) throw new Error('the program is not answering');
    if (url.startsWith('/api/day')) return reply(200, view(asks));
    return reply(404, {});
};
const winListeners = {};
let down = false;
const window = { pnT: (k, v) => k + (v ? JSON.stringify(v) : ''), pnLang: () => 'en',
    addEventListener(type, fn) { (winListeners[type] = winListeners[type] || []).push(fn); },
    dispatchEvent(ev) { for (const fn of winListeners[ev.type] || []) fn(ev); },
    matchMedia: () => ({ matches: false }) };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 8; i++) await tick(); };
global.Event = class { constructor(type) { this.type = type; } };
(async () => {
    new Function('window', 'document', 'fetch', 'localStorage', code)(window, document, fetch, localStorage);
    const out = {};
    await window.pnDay.load(false);
    await settle();
    const rows = byId['day-today'].querySelectorAll('li');
    out.today = rows.map((r) => ({ text: r.textContent, buttons: r.querySelectorAll('button').map((b) => b.textContent), due: r.classList.contains('is-due') }));
    out.next = byId['day-next'].querySelectorAll('li').map((r) => ({ text: r.textContent, buttons: r.querySelectorAll('button').length }));
    out.label = byId['day-today-label'].textContent;
    out.waiting = byId['day-waiting'].hidden ? '' : byId['day-waiting'].textContent;
    out.note = byId['day-cal-note'].textContent;
    out.permissionsHidden = byId['day-permissions'].hidden;
    out.cals = byId['day-cals'].textContent;
    out.todos = byId['day-todos'].querySelectorAll('label').map((l) => l.textContent);
    // Done and Snooze on the reminder still owed.
    const owed = rows.find((r) => r.textContent.includes('Invoices'));
    owed.querySelectorAll('button')[0].click();
    await settle();
    owed.querySelectorAll('button')[1].click();
    await settle();
    out.said = byId['day-said'].textContent;
    // The waiting calendar write: Save goes to the approvals' own route.
    byId['day-waiting'].querySelectorAll('button')[0].click();
    await settle();
    // Hide the assistant's diary on this device.
    byId['day-cals'].querySelectorAll('button')[0].click();
    await settle();
    out.hiddenToday = byId['day-today'].textContent;
    out.stored = localStorage.getItem("pn-day-hidden");
    // A task ticked, a new one added.
    const box = byId['day-todos'].querySelectorAll('input')[0];
    box.checked = true;
    fire(box, 'change');
    await settle();
    byId['day-todo-new'].value = 'Buy toner';
    fire(byId['day-todo-new'], 'keydown', { key: 'Enter' });
    await settle();
    // A new reminder, as typed.
    byId['day-new'].click();
    out.formOpen = !byId['day-new-form'].hidden;
    byId['day-new-what'].value = 'Call the bank';
    byId['day-new-date'].value = '2030-01-02';
    byId['day-new-time'].value = '09:00';
    fire(byId['day-new-form'], 'submit');
    await settle();
    out.formAfter = byId['day-new-form'].hidden;
    // Calendar writes allowed without asking: said, with the way to Permissions.
    asks = 'free';
    await window.pnDay.load(false);
    out.noteFree = byId['day-cal-note'].textContent;
    out.permissionsHiddenFree = byId['day-permissions'].hidden;
    asks = 'mixed';
    await window.pnDay.load(false);
    out.noteMixed = byId['day-cal-note'].textContent;
    // What the phone's Day tab counts: what of today is still ahead at the
    // moment the program read the day, and it is told after each read.
    out.aheadAtNoon = window.pnDay.ahead(view('free').today, new Date(t(0, 12))).map((i) => i.what);
    out.aheadAtOne = window.pnDay.ahead(view('free').today, new Date(t(0, 1))).length;
    window.pnCount = (v, n) => { out.counted = [v, Number.isInteger(n)]; };
    await window.pnDay.load(false);
    // A read for the count alone says nothing on the screen when it fails;
    // the screen's own read does.
    byId['day-said'].textContent = '';
    down = true;
    await window.pnDay.load(false, true);
    out.quietSaid = byId['day-said'].textContent;
    await window.pnDay.load(false);
    out.loudSaid = byId['day-said'].textContent;
    out.posted = posted;
    process.stdout.write(JSON.stringify(out));
    process.exit(0);
})().catch((e) => { process.stdout.write(JSON.stringify({ error: String(e.stack) })); });
`), 0o644)

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}

	var got struct {
		Error string `json:"error"`
		Today []struct {
			Text    string   `json:"text"`
			Buttons []string `json:"buttons"`
			Due     bool     `json:"due"`
		} `json:"today"`
		Next []struct {
			Text    string `json:"text"`
			Buttons int    `json:"buttons"`
		} `json:"next"`
		Label                 string   `json:"label"`
		Waiting               string   `json:"waiting"`
		Note                  string   `json:"note"`
		PermissionsHidden     bool     `json:"permissionsHidden"`
		Cals                  string   `json:"cals"`
		Todos                 []string `json:"todos"`
		Said                  string   `json:"said"`
		HiddenToday           string   `json:"hiddenToday"`
		Stored                string   `json:"stored"`
		FormOpen              bool     `json:"formOpen"`
		FormAfter             bool     `json:"formAfter"`
		NoteFree              string   `json:"noteFree"`
		PermissionsHiddenFree bool     `json:"permissionsHiddenFree"`
		NoteMixed             string   `json:"noteMixed"`
		Posted                []string `json:"posted"`
		AheadAtNoon           []string `json:"aheadAtNoon"`
		AheadAtOne            int      `json:"aheadAtOne"`
		Counted               []any    `json:"counted"`
		QuietSaid             string   `json:"quietSaid"`
		LoudSaid              string   `json:"loudSaid"`
	}

	if err := json.Unmarshal(out, &got); err != nil || got.Error != "" {
		t.Fatalf("%v %s %s", err, got.Error, out)
	}

	if strings.Join(got.AheadAtNoon, "|") != "Renew the domain|Invoices to the accountant|Call with Hosting Plus|Invoice summary" || got.AheadAtOne != 6 {
		t.Errorf("still ahead today: at noon %q, at one in the morning %d of 7", got.AheadAtNoon, got.AheadAtOne)
	}

	if len(got.Counted) != 2 || got.Counted[0] != "day" || got.Counted[1] != true {
		t.Errorf("the count told after a read: %v", got.Counted)
	}

	if got.QuietSaid != "" || !strings.Contains(got.LoudSaid, "not answering") {
		t.Errorf("a failed read: the quiet one said %q, the screen's own %q", got.QuietSaid, got.LoudSaid)
	}

	if len(got.Today) != 7 {
		t.Fatalf("today: %+v", got.Today)
	}

	for _, r := range got.Today {
		switch {
		case strings.Contains(r.Text, "Invoices to the accountant"):
			if strings.Join(r.Buttons, ",") != "day.done,day.snooze" || !r.Due {
				t.Errorf("the owed reminder: %+v", r)
			}
		case strings.Contains(r.Text, "Water the plants"):
			if strings.Join(r.Buttons, ",") != "day.snooze" || !strings.Contains(r.Text, "day.saidAt") {
				t.Errorf("a reminder said today: %+v", r)
			}
		case strings.Contains(r.Text, "Renew the domain"):
			if !strings.Contains(r.Text, "day.earlier") || !strings.Contains(r.Text, "day.lateSince") || len(r.Buttons) != 0 {
				t.Errorf("the late task: %+v", r)
			}
		case strings.Contains(r.Text, "Call with Hosting Plus"):
			if !strings.Contains(r.Text, `day.fromCalendar{"name":"Work"}`) || !strings.Contains(r.Text, `day.min{"n":20}`) {
				t.Errorf("the online event: %+v", r)
			}
		case strings.Contains(r.Text, "Night shift"):
			if !strings.Contains(r.Text, "day.earlier") || !strings.Contains(r.Text, "day.began") {
				t.Errorf("an event that began before today: %+v", r)
			}
		case strings.Contains(r.Text, "Invoice summary"):
			if !strings.Contains(r.Text, "day.k.automatic") || !strings.Contains(r.Text, "day.youStart") {
				t.Errorf("the automatic task: %+v", r)
			}
		}
	}

	if len(got.Next) != 1 || got.Next[0].Buttons != 0 || !strings.Contains(got.Next[0].Text, "Pay Ivan Ltd") {
		t.Errorf("the next days: %+v", got.Next)
	}

	if !strings.Contains(got.Label, "day.today") {
		t.Errorf("today's heading: %q", got.Label)
	}

	if !strings.Contains(got.Waiting, "Put in your online calendar: Meeting") || !strings.Contains(got.Waiting, "cc.cannotUndo") ||
		!strings.Contains(got.Waiting, "day.write") || !strings.Contains(got.Waiting, "day.refuse") {
		t.Errorf("the waiting card: %q", got.Waiting)
	}

	if got.Note != "day.asks" || !got.PermissionsHidden {
		t.Errorf("asking: %q (permissions hidden %v)", got.Note, got.PermissionsHidden)
	}

	if !strings.Contains(got.NoteMixed, `day.w.one{"name":"day.diaryName","state":"day.ws.free"}`) ||
		!strings.Contains(got.NoteMixed, `day.w.one{"name":"Work","state":"day.ws.ask"}`) {
		t.Errorf("the diary free, the online calendar asking: %q", got.NoteMixed)
	}

	if got.NoteFree != "day.free" || got.PermissionsHiddenFree {
		t.Errorf("not asking: %q (permissions hidden %v)", got.NoteFree, got.PermissionsHiddenFree)
	}

	if !strings.Contains(got.Cals, "day.diaryName") || !strings.Contains(got.Cals, `day.readAgo{"n":3} · day.readsAdds`) {
		t.Errorf("the calendars: %q", got.Cals)
	}

	if got.Stored != `["diary"]` || strings.Contains(got.HiddenToday, "Week review") || !strings.Contains(got.HiddenToday, "Call with Hosting Plus") {
		t.Errorf("hiding the diary: stored %q, today %q", got.Stored, got.HiddenToday)
	}

	if !got.FormOpen || !got.FormAfter {
		t.Errorf("the new reminder's form: open %v, closed after %v", got.FormOpen, got.FormAfter)
	}

	want := []string{
		`/api/day/reminders/7/done {}`,
		`/api/day/reminders/7/snooze {"minutes":60}`,
		`/api/approvals/31/approve {}`,
		`/api/todos/3/tick {"done":true}`,
		`/api/todos {"text":"Buy toner"}`,
		`/api/day/reminders {"what":"Call the bank","at":"2030-01-02T09:00"}`,
	}

	if strings.Join(got.Posted, "\n") != strings.Join(want, "\n") {
		t.Errorf("posted:\n%s\nwant:\n%s", strings.Join(got.Posted, "\n"), strings.Join(want, "\n"))
	}
}
