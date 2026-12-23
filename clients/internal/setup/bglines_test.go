package setup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"pn-scripts-assistant/internal/preflight"
	"regexp"
	"strings"
	"testing"
)

/*
 * What the server says and the page then shows has its Bulgarian (review
 * 15.12.2026, finding 4): Ready's notes, the organisation's reason, the
 * name step's errors and its "Saved.", the Remove of an own rule. Each line
 * goes through the page's own say(), with the words and patterns of
 * words.go, and must come out in Bulgarian.
 */
var latin = regexp.MustCompile(`[A-Za-z]{3,}`)

func TestTheServersLinesAreSaidInBulgarian(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	lines := []string{
		"Back",
		"Saved.",
		"remove",
		"not while it is set to act freely, so reading them is recorded instead",
		"the paid service is not used while what may leave is not set to open, and no model is installed here",
		"it will answer but not remember: Ollama is not running, and it is what runs a model on this machine",
		"it will answer but not remember: that model is not installed",
		"it will answer but not remember: it did not answer in time, which on a processor can mean it is simply slow",
		"Ollama is not running, and it is what runs a model on this machine",
		"it did not answer in time, which on a processor can mean it is simply slow",
		"nobody on the roster is working: every agent is suspended or retired",
		`the lead developer seat names a job it does not know, "night-watch"`,
		"give it a name, or leave Assistant",
		"8 cores  ·  memory could not be read  ·  no discrete GPU",
		"8 cores  ·  memory could not be read  ·  GPU: NVIDIA GeForce RTX 4070",
		preflight.UnreadMemoryNote,
		"that is a long name, keep it under 40 letters",
		"I do not know that language",
		"I could not read that.",
	}

	code := setupWords + "\nconst lang = 'bg';\n" + pageCode(t, "  function say(text){", "  }")

	dir := t.TempDir()
	in, _ := json.Marshal(lines)
	os.WriteFile(filepath.Join(dir, "run.js"), []byte(code+"\nconsole.log(JSON.stringify("+string(in)+".map(l => [l, say(l)])));\n"), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	var got [][2]*string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}

	for _, pair := range got {
		said := ""
		if pair[1] != nil {
			said = *pair[1]
		}

		// The seat's and the job's own names stay as they were written.
		names := strings.NewReplacer("night-watch", "", "lead developer", "", "Ollama", "", "Assistant", "", "NVIDIA GeForce RTX", "")
		if said == "" || latin.MatchString(names.Replace(said)) {
			t.Errorf("%q is said as %q", *pair[0], said)
		}
	}

	// A path's line keeps what the path is (finding 12, words.go 288).
	if !strings.Contains(setupWords, "системни библиотеки") || !strings.Contains(setupWords, "системни заглавни файлове") {
		t.Error("an apt package's line drops that it is system libraries or headers")
	}

	// Inside Where everything is, which the page does not translate.
	if !strings.Contains(setupPage, `state.chosen_drive || (pnLanguage() === "bg" ? "папката по подразбиране" : "the default folder")`) {
		t.Error("the default folder is named in English on a Bulgarian page")
	}
}

// The Bulgarian wording of the review of 15.12.2026 (findings 7 and 12).
func TestTheBulgarianWordingOfTheReview(t *testing.T) {
	if regexp.MustCompile(`": "",`).MatchString(setupWords) {
		t.Error("a line has an empty Bulgarian")
	}

	if strings.Contains(setupWords, `+ " s"`) {
		t.Error("seconds are written with a Latin s")
	}

	for _, want := range []string{
		"а асистентът работи дори без интернет",
		"извиква инструментите си в правилния вид",
		"Когато трябва да познае език, в който не е сигурен",
		"Нищо добронамерено не би поискало",
		"„Може да проверява информация за себе си“ (отделна настройка)",
		`"recommended": "препоръчан"`,
	} {
		if !strings.Contains(setupWords, want) {
			t.Errorf("the Bulgarian lacks %q", want)
		}
	}

	if strings.Contains(setupWords, "и работи дори без интернет") {
		t.Error("„и работи дори без интернет“ still leaves who works unsaid")
	}
}

/*
 * The name box shows the name the assistant keeps when it is left empty,
 * as it is (review 15.12.2026, finding 10): the page put "Асистент" over the
 * placeholder "Assistant" on a Bulgarian page, and leaving the box empty
 * keeps "Assistant".
 */
func TestTheNamePlaceholderIsTheRealDefault(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	if !strings.Contains(pageCode(t, "function renderIdentity(", "}"), `name.dataset.keep = "";`) {
		t.Error("the name box is not kept as it is")
	}

	code := setupWords + "\nconst lang = 'bg';\nconst english = new WeakMap();\nconst attrs = [\"placeholder\", \"title\", \"aria-label\"];\n" +
		pageCode(t, "  function say(text){", "  }") + "\n" + pageCode(t, "  function node(n){", "  }")

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "run.js"), []byte(code+`
function input(keep) {
  const a = { placeholder: "Assistant" };
  return { nodeType: 1, childNodes: [], dataset: keep ? { keep: "" } : {},
    hasAttribute: k => k in a || (k === "data-keep" && keep), getAttribute: k => (k === "data-keep" && keep) ? "" : (k in a ? a[k] : null), setAttribute: (k, v) => { a[k] = v; }, a };
}
const kept = input(true), plain = input(false);
node(kept); node(plain);
console.log(JSON.stringify([kept.a.placeholder, plain.a.placeholder]));
`), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	if got := strings.TrimSpace(string(raw)); got != `["Assistant","Асистент"]` {
		t.Errorf("placeholders after the Bulgarian pass: %s, want the kept one as it is", got)
	}
}
