package server

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/tools"
)

// permissionRow is what one capability's row on the Permissions screen says.
type permissionRow struct {
	Name   string   `json:"name"`
	Texts  []string `json:"texts"`
	Leaves string   `json:"leaves"`
}

// permissionsScreen is everything the Permissions screen wrote into the page.
type permissionsScreen struct {
	Rows  []permissionRow   `json:"rows"`
	Fixed map[string]string `json:"fixed"`
}

/*
 * English left in a Bulgarian text: a word in Latin letters that begins with
 * a small letter. Names of products, companies, formats and standards are the
 * same in every language and begin with a capital or are written in capitals
 * (Claude, Anthropic, OpenDocument, PDF); the few that are written small are
 * listed here by hand.
 */
var smallNamesOnABulgarianPage = map[string]bool{
	// Programs, libraries, formats and systems whose names are written small.
	"pandas": true, "matplotlib": true, "plotly": true, "glTF": true, "sRGB": true, "iOS": true,

	// The address nra.bg of the Bulgarian revenue agency.
	"nra": true, "bg": true,

	// A term as the 3D programs' own menus show it, given in brackets
	// beside its Bulgarian: "затворена (manifold) мрежа".
	"manifold": true,
}

// englishLeftIn is the English words of a text, names left out.
func englishLeftIn(text string) []string {
	var left []string

	for _, word := range regexp.MustCompile(`[A-Za-z][A-Za-z']*`).FindAllString(text, -1) {
		if word[0] >= 'a' && word[0] <= 'z' && !smallNamesOnABulgarianPage[word] {
			left = append(left, word)
		}
	}

	return left
}

/*
 * What a capability can send, as the two functions in tools/leaves.go write
 * it: every string either of them can return. Read from the source, because
 * several tools exist only on a machine with a mailbox, a calendar, a Claude
 * of its owner's or an integration, and a test brain has none of those; the
 * sentence shown for them was English on a Bulgarian screen for that reason
 * (seen 20.12.2026 in the pictures of 2.0.0: Claude and the coding agent).
 */
func everythingLeavesCanSay(t *testing.T) []string {
	t.Helper()

	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "tools", "leaves.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	said := map[string]bool{}

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || (fn.Name.Name != "Leaves" && fn.Name.Name != "Reaches") {
			continue
		}

		ast.Inspect(fn, func(n ast.Node) bool {
			ret, ok := n.(*ast.ReturnStmt)
			if !ok {
				return true
			}

			for at, result := range ret.Results {
				// A sentence put together while it runs would be on the
				// screen and not in this list (review of 2.0.2, F25).
				if _, plain := result.(*ast.BasicLit); !plain && fn.Name.Name == "Leaves" && at == 1 {
					t.Errorf("tools/leaves.go: Leaves returns something that is not a plain sentence: say it as one, " +
						"so the Bulgarian screen is held to it")
				}

				lit, ok := result.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}

				if text, err := strconv.Unquote(lit.Value); err == nil && text != "" {
					said[text] = true
				}
			}

			return true
		})
	}

	if len(said) < 15 {
		t.Fatalf("only %d sentences read from tools/leaves.go: the reader no longer fits the file", len(said))
	}

	var out []string

	for text := range said {
		out = append(out, text)
	}

	sort.Strings(out)

	return out
}

/*
 * No English is left on the Bulgarian Permissions screen.
 *
 * Seen 20.12.2026 in the pictures of 2.0.0 taken for the site: on a Bulgarian
 * page two rows said what they can send in English ("the question and the
 * files you approved, to Anthropic, under your own sign-in or key" and "the
 * task and what the agent reads, to the agent's own service, under your
 * sign-in"). The page's table of those sentences had fallen behind
 * tools.Leaves, and a sentence it does not know is shown as it came.
 *
 * This runs the page's own scripts on the server's real answer with every
 * group of tools switched on, and adds one row for every sentence
 * tools/leaves.go can return, so a tool that is not registered on a test
 * brain is held to the same rule.
 */
func TestNoEnglishIsLeftOnTheBulgarianPermissionsScreen(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	ts, _, b := newServer(t)

	for _, e := range tools.Extras() {
		if err := b.SetExtra(e.ID, true); err != nil {
			t.Fatal(err)
		}
	}

	res, err := http.Get(ts.URL + "/api/permissions")
	if err != nil {
		t.Fatal(err)
	}

	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()

	var answer map[string]any

	if err := json.Unmarshal(raw, &answer); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}

	data, _ := answer["data"].(map[string]any)
	if data == nil {
		data = answer
	}

	listed, _ := data["capabilities"].([]any)
	if len(listed) < 60 {
		t.Fatalf("only %d capabilities with every group on", len(listed))
	}

	sentences := everythingLeavesCanSay(t)

	for i, sentence := range sentences {
		listed = append(listed, map[string]any{
			"name": "zz_sentence_" + strconv.Itoa(i), "what_bg": "Проба.", "what_en": "A test.",
			"changes_something": true, "decision": "ask", "leaves": true, "leaves_what": sentence,
			"hidden": true, "hidden_by": []string{"off", "needs", "privacy"}[i%3], "only_this_run": i%2 == 0,
		})
	}

	data["capabilities"] = listed
	data["asking_changed"] = true

	bg := permissionsSaid(t, "bg-BG", data)
	en := permissionsSaid(t, "en-GB", data)

	if len(bg.Rows) != len(listed) || len(en.Rows) != len(listed) {
		t.Fatalf("the page drew %d rows in Bulgarian and %d in English of %d", len(bg.Rows), len(en.Rows), len(listed))
	}

	cyrillic := regexp.MustCompile(`[А-Яа-я]`)

	for _, row := range bg.Rows {
		for _, text := range row.Texts {
			// A row made for a sentence carries its made-up name.
			text = regexp.MustCompile(`zz[_ ]sentence[_ ]\d+`).ReplaceAllString(text, "")

			if left := englishLeftIn(text); len(left) > 0 {
				t.Errorf("%s on the Bulgarian screen says %q: English left %q", row.Name, text, left)
			}

			if strings.ContainsAny(text, "—–") {
				t.Errorf("%s carries a dash: %q", row.Name, text)
			}
		}

		if row.Leaves == "" || !cyrillic.MatchString(row.Leaves) {
			t.Errorf("%s does not say in Bulgarian whether anything leaves: %q", row.Name, row.Leaves)
		}
	}

	for id, text := range bg.Fixed {
		if !cyrillic.MatchString(text) {
			t.Errorf("#%s on the Bulgarian screen says %q", id, text)
		}

		if left := englishLeftIn(text); len(left) > 0 {
			t.Errorf("#%s on the Bulgarian screen says %q: English left %q", id, text, left)
		}
	}

	// The English screen still says each sentence as tools.Leaves wrote it.
	said := map[string]bool{}

	for _, row := range en.Rows {
		said[row.Leaves] = true
	}

	for _, sentence := range sentences {
		if !said["Can send: "+sentence] {
			t.Errorf("the English screen does not say %q", sentence)
		}
	}
}

// permissionsSaid runs i18n.js and permissions.js in node, with the
// browser's language set and a small page, on the answer given, and returns
// what the screen says.
func permissionsSaid(t *testing.T, language string, data map[string]any) permissionsScreen {
	t.Helper()

	dir := t.TempDir()

	for _, name := range []string{"i18n.js", "permissions.js"} {
		os.WriteFile(filepath.Join(dir, name), []byte(readAsset(t, filepath.Join("js", name))), 0o644)
	}

	answer, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(dir, "permissions.json"), answer, 0o644)

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(`
const fs = require('fs');
const path = require('path');
const dir = process.argv[2];
const read = (name) => fs.readFileSync(path.join(dir, name), 'utf8');
class Node {
    constructor(tag) { this.tag = tag; this.kids = []; this.own = ''; this.dataset = {}; this.attrs = {};
        this.className = ''; this.hidden = false; this.parent = null; this.value = ''; this.style = {}; }
    get textContent() { return this.own + this.kids.map((k) => k.textContent).join(' '); }
    set textContent(v) { this.own = String(v == null ? '' : v); this.kids = []; }
    appendChild(k) { k.parent = this; this.kids.push(k); return k; }
    append(...ks) { for (const k of ks) this.appendChild(k); }
    remove() { if (this.parent) this.parent.kids = this.parent.kids.filter((k) => k !== this); this.parent = null; }
    setAttribute(n, v) { this.attrs[n] = String(v); }
    getAttribute(n) { return this.attrs[n]; }
    addEventListener() {}
    get isConnected() { return true; }
    get options() { return this.kids.filter((k) => k.tag === 'option'); }
    all() { return this.kids.flatMap((k) => [k, ...k.all()]); }
    querySelector(sel) { const cls = sel.replace(/^\./, ''); return this.all().find((k) => k.className.split(' ').includes(cls)) || null; }
    querySelectorAll(sel) { const cls = sel.replace(/^\./, ''); return this.all().filter((k) => k.className.split(' ').includes(cls)); }
}
const byId = {};
const ids = ['freedom', 'freedom-summary', 'freedom-means', 'look-online', 'permissions-privacy-note', 'permissions-said',
    'cite-sources', 'permissions-count', 'control-summary', 'control-filter', 'permissions-list', 'permissions-empty',
    'asking-banner', 'asking-banner-text', 'asking-banner-ok', 'asking-banner-see'];
for (const id of ids) byId[id] = new Node(id === 'freedom' || id === 'control-filter' ? 'select' : 'div');
byId['control-filter'].value = 'all';
Object.defineProperty(globalThis, 'navigator', { value: { language: process.argv[3] }, configurable: true });
globalThis.window = globalThis;
window.dispatchEvent = () => true;
window.addEventListener = () => {};
globalThis.CustomEvent = function () {};
globalThis.document = { readyState: 'complete', querySelectorAll: () => [], querySelector: () => null,
    getElementById: (id) => byId[id] || null, documentElement: { dataset: {}, style: { setProperty() {} } },
    addEventListener: () => {}, createElement: (tag) => new Node(tag), activeElement: null };
globalThis.setInterval = () => 0;
const body = JSON.parse(read('permissions.json'));
globalThis.fetch = (url) => String(url) === '/api/permissions'
    ? Promise.resolve({ ok: true, status: 200, json: async () => body })
    : Promise.reject(new Error('no server here'));
(0, eval)(read('i18n.js'));
(0, eval)(read('permissions.js'));
const tick = () => new Promise((r) => setTimeout(r, 0));
(async () => {
    for (let i = 0; i < 12; i++) await tick();
    const rows = byId['permissions-list'].kids.map((item) => {
        const name = item.querySelector('permit-name');
        const texts = [];
        for (const k of item.all()) {
            if (k.own) texts.push(k.own);
            if (k.attrs['aria-label']) texts.push(k.attrs['aria-label']);
        }
        const leaves = item.querySelector('permit-leaves');
        return { name: name ? name.title : '', texts, leaves: leaves ? leaves.textContent : '' };
    });
    const fixed = {};
    for (const id of ['freedom-summary', 'freedom-means', 'permissions-privacy-note', 'control-summary', 'asking-banner-text']) {
        fixed[id] = byId[id].textContent;
    }
    fixed['mail-to'] = window.pnLeavesWhat('mail to example.com').replace('example.com', '');
    process.stdout.write(JSON.stringify({ rows, fixed }));
})().catch((e) => { console.error(e); process.exit(1); });
`), 0o644)

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir, language).CombinedOutput()
	if err != nil {
		t.Fatalf("the page's scripts failed: %v\n%s", err, out)
	}

	var said permissionsScreen

	if err := json.Unmarshal(out, &said); err != nil {
		t.Fatalf("the page's scripts said %s: %v", out, err)
	}

	return said
}

/*
 * The private mode has one name in Bulgarian: „частен режим“, as the
 * Settings screen, the first run and the guides call it. Four older lines
 * (the Models screen, the System screen, the conversation's mode word)
 * called the same mode „поверителен“, so a person met two names for one
 * switch, and the site's Bulgarian page a third.
 */
func TestThePrivateModeHasOneBulgarianName(t *testing.T) {
	words := readAsset(t, filepath.Join("js", "i18n.js"))

	for _, line := range strings.Split(words, "\n") {
		if strings.Contains(line, "поверителен") {
			t.Errorf("the mode is called „частен“: %s", strings.TrimSpace(line))
		}
	}

	for _, want := range []string{"'mdl.privacy.private': ['private', 'частен режим']", "'cc.mode.private': ['private', 'частен']",
		"'частен · нищо не напуска този компютър (по подразбиране)'"} {
		if !strings.Contains(words, want) {
			t.Errorf("i18n.js does not say %s", want)
		}
	}
}
