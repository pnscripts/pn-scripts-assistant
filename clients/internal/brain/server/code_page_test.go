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
 * The Code screen (interface 2.0, step 6; code.js). Its words exist in
 * both languages and every element it draws into is on the page; in node,
 * on the stand-in document of shell_page_test.go: the steps in the
 * server's words, the difference file by file, Accept asking a second time
 * when the tests have not passed since the last change, a command allowed
 * once, a fix sent as typed, Undo by the change's id, and a task started
 * with the folder, model and access chosen.
 */

func TestTheCodeScreenHasEveryWordAndElement(t *testing.T) {
	script, _ := assets.ReadFile("assets/js/code.js")
	i18n, _ := assets.ReadFile("assets/js/i18n.js")
	page, _ := assets.ReadFile("assets/index.html")

	keys := map[string]bool{}

	for _, m := range regexp.MustCompile(`'(code\.[a-zA-Z.]*[a-zA-Z])'`).FindAllStringSubmatch(string(script), -1) {
		keys[m[1]] = true
	}

	for _, m := range regexp.MustCompile(`data-i18n(?:-label|-placeholder)?="(code\.[A-Za-z0-9.]+)"`).FindAllStringSubmatch(string(page), -1) {
		keys[m[1]] = true
	}

	// The refusals the server names by key, and the step kinds it sends.
	for _, k := range []string{"busy", "waiting", "untried", "model", "norun", "toobig", "moved", "shown", "privacy"} {
		keys["code.e."+k] = true
	}

	for key := range keys {
		if key == "code.e" {
			continue
		}

		line := regexp.MustCompile(`'` + regexp.QuoteMeta(key) + `': \[\s*'[^']+',\s*'[^']+'`)
		if !line.Match(i18n) {
			t.Errorf("i18n.js has no English and Bulgarian for %s", key)
		}
	}

	for _, m := range regexp.MustCompile(`el\('([a-z0-9-]+)'\)`).FindAllStringSubmatch(string(script), -1) {
		if !strings.Contains(string(page), `id="`+m[1]+`"`) {
			t.Errorf("code.js draws into #%s, which is not on the page", m[1])
		}
	}

	for _, want := range []string{
		`<script src="/js/code.js"></script>`,
		`<button type="button" class="nav-item" data-view="code" id="nav-code">`,
		`<section class="view view-code" data-view="code" hidden>`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %s", want)
		}
	}

	// Other programs keep their way in.
	if !regexp.MustCompile(`(?s)id="nav-more".*data-view="programs" id="nav-programs"`).Match(page) {
		t.Error("Programs are not under More sections")
	}
}

func TestTheCodeScreenDrawsTheWorkAndAnswersEachPress(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, _ := assets.ReadFile("assets/js/code.js")
	os.WriteFile(filepath.Join(dir, "code.js"), src, 0o644)

	page, _ := assets.ReadFile("assets/index.html")
	start := strings.Index(string(page), `<section class="view view-code"`)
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
const code = fs.readFileSync(path.join(process.argv[2], 'code.js'), 'utf8');
const byId = {};
const holder = h('div', { class: 'code' });
const section = h('section', { class: 'view', 'data-view': 'code' }, holder);
for (const id of `+string(idsJSON)+`) {
    const tag = /^code-(step-list|kept|recent)$/.test(id) ? 'ul' : (/(form|task)$/.test(id) ? 'form' : (/words|path/.test(id) ? 'input' : (id === 'code-model-pick' ? 'select' : 'div')));
    const e = h(tag, { id }); byId[id] = e; holder.appendChild(e);
}
for (const a of ['read', 'folder', 'full']) byId['code-access'].appendChild(h('button', { 'data-access': a }));
byId['code-folder-form'].hidden = true; byId['code-fix-form'].hidden = true;
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
El.prototype.replaceChildren = function (...kids) { this.children = []; this.text = ''; for (const k of kids) this.appendChild(k); };
El.prototype.click = function () { fire(this, 'click', { target: this }); };
El.prototype.append = function (...kids) { for (const k of kids) this.appendChild(k); };
El.prototype.focus = function () {};
const nav = h('button', { class: 'nav-item', 'data-view': 'code' });
const body = h('body', {}, section, nav);
const document = { body, documentElement: h('html'), getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
const run = (state) => ({ id: 'r1', folder: '/home/anna/Projects/reports', task: 'Add a due column.', access: 'folder',
    model: { name: 'qwen3:14b', label: 'qwen3:14b', local: true }, state, summary: 'Added the due column.',
    steps: [ { kind: 'read', n: 4, state: 'done', took: 1.2e9 }, { kind: 'wrote', n: 2, state: 'done', took: 18e9 },
             { kind: 'tests', state: 'failed', text: 'make test', took: 3.4e9, tests: { command: 'make test', ok: false, known: true, passed: 11, failed: 1 } },
             { kind: 'waits', state: 'waiting' } ],
    changes: [ { path: 'report.py', status: 'changed', added: 2, removed: 1, hunks: [ { lines: [ { op: ' ', text: 'def build_rows(invoices):' }, { op: '-', text: 'old' }, { op: '+', text: 'new' } ] } ] },
               { path: 'test_report.py', status: 'added', added: 3, removed: 0, hunks: [ { lines: [ { op: '+', text: 'def test_due_column():' } ] } ] } ],
    fresh: false, no_tests: false, seen: 'f1', pending: state === 'asking' ? { id: 2, command: 'npm install' } : null });
let state = { models: [ { id: 'ollama:qwen3:14b', name: 'qwen3:14b', label: 'qwen3:14b', local: true },
                        { id: 'api:anthropic', name: 'claude', label: 'claude', local: false, service: 'Anthropic' } ],
    chosen: 'ollama:qwen3:14b', recent: ['/home/anna/Projects/reports'], home: '/home/anna', kernel: true, agents: [],
    accepted: [ { id: 'k1', task: 'Rename', summary: 'Renamed a function in utils.py. More words.', folder: '/home/anna/x', at: new Date().toISOString(), files: ['utils.py', 'a.py', 'b.py'] } ],
    run: run('ready') };
const posted = [];
const reply = (status, body) => ({ ok: status < 400, status, json: async () => body });
const fetch = async (url, init) => {
    if (init && init.method === 'POST') {
        posted.push(url + ' ' + (init.body || ''));
        if (url === '/api/code/accept') return reply(200, { files: ['report.py'], folder: '/home/anna/Projects/reports' });
        return reply(200, {});
    }
    if (url === '/api/code' && down) throw new Error('the program is not answering');
    if (url === '/api/code') return reply(200, state);
    return reply(404, {});
};
let down = false;
const counted = [];
const window = { pnT: (k, v) => k + (v ? JSON.stringify(v) : ''), pnLang: () => 'en', addEventListener() {},
    pnCount: (view, n) => counted.push(view + ':' + n),
    matchMedia: () => ({ matches: false }) };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 8; i++) await tick(); };
(async () => {
    new Function('window', 'document', 'fetch', 'localStorage', code)(window, document, fetch, localStorage);
    const out = {};
    // Before the first read the phone's one line already names itself: an
    // empty button is a box with no name on a phone.
    out.whereBefore = byId['code-where'].textContent;
    await window.pnCode.load();
    await settle();
    out.steps = byId['code-step-list'].querySelectorAll('li').map((li) => li.textContent);
    out.changes = byId['code-changes-label'].textContent;
    out.files = byId['code-files'].textContent;
    out.accept = byId['code-accept'].textContent;
    out.untried = byId['code-untried'].textContent;
    out.taskHidden = byId['code-task'].hidden;
    out.models = byId['code-models'].querySelectorAll('button').map((b) => b.textContent + '=' + b.getAttribute('aria-pressed'));
    out.folder = byId['code-folder'].textContent;
    out.kept = byId['code-kept'].textContent;
    out.how = byId['code-how'].textContent;
    out.others = byId['code-others-lead'].textContent;
    // Accept with failing tests: the first press only arms it.
    byId['code-accept'].click();
    await settle();
    out.armed = byId['code-accept'].textContent;
    out.postedAfterFirst = posted.length;
    byId['code-accept'].click();
    await settle();
    // A fix, as typed.
    state.run = run('ready');
    await window.pnCode.load();
    byId['code-fix'].click();
    byId['code-fix-words'].value = 'Check the date too.';
    fire(byId['code-fix-form'], 'submit');
    await settle();
    // A command waiting: allowed once.
    state.run = run('asking');
    await window.pnCode.load();
    out.pendingShown = !byId['code-pending'].hidden;
    out.command = byId['code-command'].textContent;
    byId['code-allow'].click();
    await settle();
    // Undo an accepted change.
    state.run = null;
    await window.pnCode.load();
    byId['code-kept'].querySelectorAll('button')[0].click();
    await settle();
    // A new task with the key's model and reading only.
    byId['code-models'].querySelectorAll('button')[1].click();
    byId['code-access'].querySelectorAll('button')[0].click();
    byId['code-task-words'].value = 'Why do the tests fail?';
    fire(byId['code-task'], 'submit');
    await settle();
    out.posted = posted;
    // The phone's menu is told after each read whether a command waits; a
    // read for that alone says nothing on the screen when it fails.
    out.counted = [...new Set(counted)];
    byId['code-said'].textContent = '';
    down = true;
    await window.pnCode.load(true);
    out.quietSaid = byId['code-said'].textContent;
    await window.pnCode.load();
    out.loudSaid = byId['code-said'].textContent;
    process.stdout.write(JSON.stringify(out));
    process.exit(0);
})().catch((e) => { process.stdout.write(JSON.stringify({ error: String(e.stack) })); });
`), 0o644)

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}

	var got struct {
		Error            string   `json:"error"`
		Steps            []string `json:"steps"`
		Changes          string   `json:"changes"`
		Files            string   `json:"files"`
		Accept           string   `json:"accept"`
		Untried          string   `json:"untried"`
		TaskHidden       bool     `json:"taskHidden"`
		Models           []string `json:"models"`
		Folder           string   `json:"folder"`
		Kept             string   `json:"kept"`
		How              string   `json:"how"`
		Others           string   `json:"others"`
		Armed            string   `json:"armed"`
		PostedAfterFirst int      `json:"postedAfterFirst"`
		PendingShown     bool     `json:"pendingShown"`
		Command          string   `json:"command"`
		Posted           []string `json:"posted"`
		Counted          []string `json:"counted"`
		QuietSaid        string   `json:"quietSaid"`
		LoudSaid         string   `json:"loudSaid"`
		WhereBefore      string   `json:"whereBefore"`
	}

	if err := json.Unmarshal(out, &got); err != nil || got.Error != "" {
		t.Fatalf("%v %s %s", err, got.Error, out)
	}

	wantSteps := []string{
		`✓code.s.read{"n":4}1.2 s`,
		`✓code.s.wrote{"n":2}18 s`,
		`✕code.s.failed{"f":1,"t":12}3.4 s`,
		`○code.s.waitscode.waiting`,
	}

	if strings.Join(got.Steps, "\n") != strings.Join(wantSteps, "\n") {
		t.Errorf("steps:\n%s", strings.Join(got.Steps, "\n"))
	}

	if got.Changes != `code.changes{"files":"code.files{\"n\":2}"}` || !strings.Contains(got.Files, "report.py+2 −1") ||
		!strings.Contains(got.Files, `test_report.pycode.added{"n":3}`) || !strings.Contains(got.Files, "def build_rows(invoices):") {
		t.Errorf("changes %q files %q", got.Changes, got.Files)
	}

	if got.Accept != "code.accept" || got.Untried != "code.untriedNote" || !got.TaskHidden {
		t.Errorf("accept %q, note %q, task box hidden %v", got.Accept, got.Untried, got.TaskHidden)
	}

	if strings.Join(got.Models, ",") != `code.local{"name":"qwen3:14b"}=true,code.yourKey=false` {
		t.Errorf("models %v", got.Models)
	}

	if got.Folder != `code.folderIs{"path":"~/Projects/reports"}` {
		t.Errorf("folder %q", got.Folder)
	}

	if !strings.Contains(got.Kept, "Renamed a function in utils.py.") || strings.Contains(got.Kept, "More words") ||
		!strings.Contains(got.Kept, `code.files{"n":3}`) {
		t.Errorf("kept %q", got.Kept)
	}

	if !strings.Contains(got.How, "code.how.kernel") || !strings.Contains(got.How, "code.how.local") || got.Others != "code.noOthers" {
		t.Errorf("how %q others %q", got.How, got.Others)
	}

	if strings.Join(got.Counted, ",") != "code:0,code:1" {
		t.Errorf("the phone is told whether a command waits: %v", got.Counted)
	}

	if !strings.HasPrefix(got.WhereBefore, "code.where") || !strings.Contains(got.WhereBefore, "code.noFolder") {
		t.Errorf("before the first read the phone's line (the button that opens the controls) says %q", got.WhereBefore)
	}

	if got.QuietSaid != "" || !strings.Contains(got.LoudSaid, "not answering") {
		t.Errorf("a failed read: the quiet one said %q, the screen's own %q", got.QuietSaid, got.LoudSaid)
	}

	if got.Armed != "code.acceptAnyway" || got.PostedAfterFirst != 0 {
		t.Errorf("the first press: %q, %d posted", got.Armed, got.PostedAfterFirst)
	}

	if !got.PendingShown || got.Command != "npm install" {
		t.Errorf("the command waiting: %v %q", got.PendingShown, got.Command)
	}

	want := []string{
		`/api/code/accept {"seen":"f1","anyway":true}`,
		`/api/code/fix {"words":"Check the date too."}`,
		`/api/code/answer {"id":2,"yes":true}`,
		`/api/code/undo/k1 {}`,
		`/api/code/start {"folder":"/home/anna/Projects/reports","task":"Why do the tests fail?","model":"api:anthropic","access":"read","lang":"en","agent":""}`,
	}

	if strings.Join(got.Posted, "\n") != strings.Join(want, "\n") {
		t.Errorf("posted:\n%s\nwant:\n%s", strings.Join(got.Posted, "\n"), strings.Join(want, "\n"))
	}
}
