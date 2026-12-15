package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// pageCode is the page's script from the line that begins with start to the
// first line after it that begins with end, inclusive.
func pageCode(t *testing.T, start, end string) string {
	t.Helper()

	i := strings.Index(setupPage, "\n"+start)
	if i < 0 {
		t.Fatalf("the page has no %q", start)
	}

	rest := setupPage[i+1:]
	j := strings.Index(rest, "\n"+end)

	if j < 0 {
		t.Fatalf("no %q after %q", end, start)
	}

	return rest[:j+1+len(end)]
}

/*
 * Every Ready button opens a step a person can see, the one that fixes the
 * check (review 15.12.2026):
 *
 *   - "Choose a folder" went to Where it lives, which is hidden on a machine
 *     with one drive, so the button did nothing.
 *   - Somewhere to remember is the embedding model, installed by What it
 *     needs, not chosen on the model step.
 */
func TestEveryReadyButtonOpensTheStepThatFixesIt(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	code := pageCode(t, "const STEPS = [", "];") + "\n" +
		pageCode(t, "function visibleSteps(", "}") + "\n" +
		pageCode(t, "const TICK_FIX = {", "};") + "\n" +
		pageCode(t, "function goTo(", "}")

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "run.js"), []byte(`
let brainWay = "", step = 0, lastState = null;
const document = { createElement: () => ({ classList: { add() {} } }) };
const window = { scrollTo() {} };
const refresh = () => {};
`+code+`
const out = {};
for (const drives of [["/"], ["/", "/media/usb"]]) {
  lastState = { drives: drives.map(p => ({ path: p })), requirements: [] };
  for (const [id, fix] of Object.entries(TICK_FIX)) {
    step = -1;
    goTo(fix.step, fix.label).onclick();
    const on = visibleSteps(lastState)[step];
    out[drives.length + ":" + id] = on ? on.id : "nothing";
  }
}
console.log(JSON.stringify(out));
`), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	got := strings.TrimSpace(string(raw))

	for _, want := range []string{`"1:home":"where"`, `"2:home":"where"`, `"1:remember":"needs"`, `"1:think":"brain"`, `"1:hear":"needs"`} {
		if !strings.Contains(got, want) {
			t.Errorf("want %s in %s", want, got)
		}
	}
}
