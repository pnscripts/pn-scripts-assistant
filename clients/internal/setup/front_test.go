package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// node runs a script with the page's word table loaded and returns what it
// printed.
func node(t *testing.T, code string) string {
	t.Helper()

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "run.js"), []byte(setupWords+"\n"+code), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	return strings.TrimSpace(string(raw))
}

/*
 * The first run is the board (73CM, FirstRun): its step row, heading,
 * cards, search, the count, the preparing card with Pause and Details, and
 * Continue with „Ще избера по-късно“. Everything technical stays, behind
 * Details.
 */
func TestTheFirstRunIsTheBoard(t *testing.T) {
	page := servedPage()

	for _, want := range []string{
		`id="front"`, `class="fr-steps"`, `id="fr-title"`, `id="fr-cards"`, `id="fr-search"`, `id="fr-all"`,
		`id="fr-count"`, `id="fr-prep"`, `role="progressbar"`, `id="fr-pause"`, `id="fr-details"`,
		`aria-controls="details-area"`, `id="fr-continue"`, `id="fr-later"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the first run has no %s", want)
		}
	}

	// Behind Details, every step of before, its checks and fixes, the log
	// and the old way to start.
	i := strings.Index(page, `id="details-area"`)
	if i < 0 {
		t.Fatal("there is no Details area")
	}

	behind := page[i:]
	for _, id := range []string{"step-welcome", "step-where", "step-brain", "step-needs", "step-name", "step-voice", "step-privacy", "step-leave", "step-apply", "ready-ticks", "overview", "progress", "continue"} {
		if !strings.Contains(behind, `id="`+id+`"`) {
			t.Errorf("%s is not behind Details", id)
		}
	}

	if !strings.Contains(page[i-200:i+80], "hidden") {
		t.Error("Details is open before it is asked for")
	}
}

// Every line the front says has its Bulgarian, the board's words.
func TestTheFirstRunSpeaksTheBoardsBulgarian(t *testing.T) {
	got := node(t, `
const say = (t) => { if (BG[t] !== undefined) return BG[t]; for (const [re, fn] of BG_PATTERNS) { const m = t.match(re); if (m) return fn(m); } return null; };
console.log(JSON.stringify([
  "What for", "A first task", "A phone, if you like", "How can I help you?",
  "Choose one or more. You can change them at any time.", "Search for a profile, for example “car”",
  "Show all 30 profiles", "Chosen: 2", "Preparing the assistant for this computer", "64 %, about 2 minutes",
  "Downloaded once. After that it works without the internet and nothing leaves the computer.",
  "Pause", "Details", "Continue", "I will choose later",
].map(say)));
`)

	want := `["За какво","Първа задача","Телефон, по желание","С какво да ви помагам?",` +
		`"Изберете едно или повече. Можете да ги смените по всяко време.","Търсете профил, например „кола“",` +
		`"Покажи всички 30 профила","Избрани: 2","Подготвям асистента за този компютър","64 %, около 2 минути",` +
		`"Изтегля се веднъж. После работи без интернет и нищо не напуска компютъра.",` +
		`"Пауза","Подробности","Продължи","Ще избера по-късно"]`

	if got != want {
		t.Fatalf("the board's words came out as\n%s\nwant\n%s", got, want)
	}

	// And every other fixed line the front's script sets.
	front := setupPage[strings.Index(setupPage, "the first run's front (73CM, FirstRun)"):]
	keys := map[string]bool{}

	for _, m := range regexp.MustCompile(`(?m)^  "((?:[^"\\]|\\.)*)":`).FindAllStringSubmatch(setupWords, -1) {
		keys[m[1]] = true
	}

	for _, m := range regexp.MustCompile(`(?:textContent = |\? |: |return )"([A-Z][^"]+)"`).FindAllStringSubmatch(front, -1) {
		line := m[1]
		if strings.HasSuffix(line, " ") || strings.HasPrefix(line, "model:") || line == "M5 12l5 5 9-10" || line == strings.ToUpper(line) {
			continue
		}

		if !keys[line] {
			t.Errorf("%q has no Bulgarian", line)
		}
	}
}

/*
 * The card's number is the whole plan: each piece weighs what it
 * downloads, the one under way by its own percent; a pause is not the
 * end, and the time left comes from how fast the last minute went.
 */
func TestThePreparingCardCountsTheWholePlan(t *testing.T) {
	code := pageCode(t, "function sizeInGB(", "}") + "\n" +
		pageCode(t, "function prepFraction(", "}") + "\n" +
		pageCode(t, "function prepLeft(", "}")

	got := node(t, code+`
const st = (o) => Object.assign({
  prepare: { plan: ["Ollama", "Embedding model", "model:"] },
  requirements: [{ name: "Ollama", size: "1.0 GB" }, { name: "Embedding model", size: "1.0 GB" }],
  model_options: [{ recommended: true, size: "2.0 GB" }],
  step_total: 3,
  step_target: ["", "Ollama", "Embedding model", "model:"][o.step_now || 0],
}, o);
const r = (f) => f === null ? null : Math.round(f * 100);
console.log(JSON.stringify([
  r(prepFraction(st({ busy: true, step_now: 1, percent: 50 }))),
  r(prepFraction(st({ busy: true, step_now: 3, percent: 50 }))),
  r(prepFraction(st({ busy: false, step_now: 3, percent: 100 }))),
  r(prepFraction(st({ busy: false, step_now: 2, prepare: { plan: ["Ollama", "Embedding model", "model:"], paused: true }, percent: 10 }))),
  r(prepFraction(st({ prepare: { plan: [] } }))),
  // One piece installed under Details is not the plan's end (review N2).
  r(prepFraction(st({ prepare: { plan: ["model:"] }, busy: false, step_total: 1, step_now: 1, step_target: "Voice (speaking)" }))),
  prepLeft([[0, 0.1], [60000, 0.2]]),
  prepLeft([[0, 0.9], [60000, 0.99]]),
  prepLeft([[0, 0.1], [5000, 0.2]]),
]));
`)

	if want := `[13,75,100,28,null,null,"about 8 minutes","under a minute",""]`; got != want {
		t.Fatalf("the card says %s, want %s", got, want)
	}
}

/*
 * „Всичко е готово“ is said only when every check passed (owner
 * 15.12.2026: "Everything is ready." beside rows marked „!“). A check it
 * can live without is counted and named as such.
 */
func TestReadyIsSaidOnlyWhenEveryCheckPassed(t *testing.T) {
	code := pageCode(t, "function startWording(", "}")

	got := node(t, "let readyTicks = [];\n"+code+`
const out = [];
for (const ticks of [[{state: "yes"}], [{state: "yes"}, {state: "partly"}], [{state: "partly"}, {state: "partly"}], [{state: "no"}, {state: "partly"}]]) {
  readyTicks = ticks;
  out.push(startWording().status);
}
console.log(JSON.stringify(out));
`)

	want := `["Everything is ready.","Ready. 1 thing above can be better; it works without it.",` +
		`"Ready. 2 things above can be better; it works without them.",` +
		`"1 check did not pass. Fix it with its button above, or start anyway."]`

	if got != want {
		t.Fatalf("the end says %s, want %s", got, want)
	}

	for _, line := range []string{"Ready. 1 thing above can be better; it works without it.", "Ready. 2 things above can be better; it works without them."} {
		if bg := node(t, `const say = (t) => { if (BG[t] !== undefined) return BG[t]; for (const [re, fn] of BG_PATTERNS) { const m = t.match(re); if (m) return fn(m); } return null; };
console.log(JSON.stringify(say(`+"\""+line+"\""+`)));`); bg == "null" {
			t.Errorf("%q has no Bulgarian", line)
		}
	}
}
