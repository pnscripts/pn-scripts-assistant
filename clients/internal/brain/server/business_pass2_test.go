package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * A card that waits for the office after its person's yes waits for
 * somebody else (2.0.0, the pictures of the second pass): it has its own
 * heading and is not counted in "Waiting for you".
 */
func TestACardThatWaitsForTheOfficeIsNotCountedAsWaitingForMe(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	os.WriteFile(filepath.Join(dir, "dashboard.js"), []byte(readAsset(t, filepath.Join("js", "dashboard.js"))), 0o644)
	os.WriteFile(filepath.Join(dir, "run.js"), []byte(`
const fs = require('fs');
const dir = process.argv[2];
function node(id) {
    return { id, hidden: false, textContent: '', children: [], style: {}, dataset: {},
        classList: { add() {}, remove() {}, toggle() {}, contains: () => false },
        append() {}, appendChild(c) { return c; }, prepend() {}, remove() {}, setAttribute() {}, getAttribute: () => null,
        addEventListener() {}, querySelector: () => null, querySelectorAll: () => [], getContext: () => null,
        getBoundingClientRect: () => ({ width: 0, height: 0 }) };
}
const nodes = {};
globalThis.window = globalThis;
window.addEventListener = () => {};
window.dispatchEvent = () => true;
globalThis.requestAnimationFrame = () => 0;
globalThis.setInterval = () => 0;
globalThis.setTimeout = () => 0;
globalThis.fetch = () => new Promise(() => {});
globalThis.document = { readyState: 'complete', addEventListener() {}, getElementById: (id) => (nodes[id] = nodes[id] || node(id)),
    querySelector: () => null, querySelectorAll: () => [], createElement: (t) => node(t), documentElement: node('html'), body: node('body') };
eval(fs.readFileSync(dir + '/dashboard.js', 'utf8'));
const count = () => [String(nodes['waiting-count'].textContent), nodes['waiting-count'].hidden, String(nodes['bell-count'].textContent), nodes['bell-count'].hidden];
const out = {};
nodes.approvals = node('approvals');
nodes.lessons = node('lessons');
const mine = node('card'), theirs = node('card');
theirs.dataset.office = 'waiting';
nodes.approvals.children = [mine, theirs];
window.pnCountWaiting(0);
out.both = count();
nodes.approvals.children = [theirs];
window.pnCountWaiting(0);
out.office = count();
out.emptySaid = nodes['waiting-empty'].hidden === false;
process.stdout.write(JSON.stringify(out));
`), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("the page's script: %v\n%s", err, raw)
	}

	var got struct {
		Both, Office []any
		EmptySaid    bool
	}

	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("the page's script said %s: %v", raw, err)
	}

	if len(got.Both) != 4 || got.Both[0] != "1" || got.Both[2] != "1" {
		t.Errorf("one card for me and one that waits for the office are counted as %v, want 1", got.Both)
	}

	if len(got.Office) != 4 || got.Office[1] != true || got.Office[3] != true {
		t.Errorf("a card that waits for the office alone is counted: %v", got.Office)
	}

	// The card is still on the screen, so nothing says the list is empty.
	if got.EmptySaid {
		t.Error("\"nothing needs a decision\" is said above a card")
	}

	// The card says whom it waits for in its heading, in both languages,
	// on the conversation's panel and on the day's page.
	console := readAsset(t, filepath.Join("js", "console.js"))
	day := readAsset(t, filepath.Join("js", "day.js"))
	words := readAsset(t, filepath.Join("js", "i18n.js"))

	for name, src := range map[string]string{"console.js": console, "day.js": day} {
		if !strings.Contains(src, "'office.cardWaits'") {
			t.Errorf("%s heads a card that waits for the office as one that waits for its person", name)
		}
	}

	if !strings.Contains(console, "card.dataset.office = 'waiting'") {
		t.Error("console.js does not mark the card that waits for the office")
	}

	if !strings.Contains(words, "'office.cardWaits': ['Waits for your office', 'Чака вашия офис']") {
		t.Error("the heading has no words")
	}
}
