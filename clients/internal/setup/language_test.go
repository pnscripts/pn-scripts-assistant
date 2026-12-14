package setup

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
)

/*
 * The language chosen in the wizard reaches the program's settings, so the
 * main page opens in the same one: on a press of the switch, and at the end
 * for a language nobody had to press for.
 */
func TestTheChosenLanguageReachesTheProgramsSettings(t *testing.T) {
	t.Setenv(config.InterfaceLanguageSetting, "")
	t.Setenv("BRAIN_LANGUAGE", "")

	server, envPath := startServer(t)

	if state := getJSON(t, server.URL()+"/state"); state["language"] != "" {
		t.Fatalf("a language before anybody chose one: %v", state["language"])
	}

	if got := postJSON(t, server.URL()+"/language", `{"language":"bg"}`); got["ok"] != true {
		t.Fatalf("the language was not saved: %v", got)
	}

	cfg, err := config.LoadFrom(envPath)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.InterfaceLanguage != "bg" {
		t.Fatalf("the settings name %q, want bg", cfg.InterfaceLanguage)
	}

	if state := getJSON(t, server.URL()+"/state"); state["language"] != "bg" {
		t.Fatalf("a wizard opened again is not told: %v", state["language"])
	}

	// Saved by the program afterwards, the choice is still there.
	saved := t.TempDir()

	if err := cfg.Save(saved); err != nil {
		t.Fatal(err)
	}

	if again, err := config.LoadFrom(filepath.Join(saved, config.FileName)); err != nil || again.InterfaceLanguage != "bg" {
		t.Fatalf("the choice did not survive a save: %q, %v", again.InterfaceLanguage, err)
	}

	// The other way round, at the end, with no press of the switch.
	if got := postJSON(t, server.URL()+"/done", `{"language":"en"}`); got["ok"] != true {
		t.Fatalf("the end was not taken: %v", got)
	}

	if cfg, err := config.LoadFrom(envPath); err != nil || cfg.InterfaceLanguage != "en" {
		t.Fatalf("the language at the end was not kept: %q, %v", cfg.InterfaceLanguage, err)
	}

	// Only a language the wizard has, and the refusal can be said in Bulgarian.
	got := postJSON(t, server.URL()+"/language", `{"language":"de"}`)
	if got["ok"] != false {
		t.Fatalf("a language the wizard does not have was taken: %v", got)
	}

	if said, known := inBulgarian(got["error"].(string)); !known || !cyrillic.MatchString(said) {
		t.Errorf("the refusal has no Bulgarian: %q", got["error"])
	}

	if cfg, err := config.LoadFrom(envPath); err != nil || cfg.InterfaceLanguage != "en" {
		t.Fatalf("a refused language changed the settings: %q, %v", cfg.InterfaceLanguage, err)
	}

	// The end with nothing said changes nothing.
	postJSON(t, server.URL()+"/done", `{}`)

	if cfg, err := config.LoadFrom(envPath); err != nil || cfg.InterfaceLanguage != "en" {
		t.Fatalf("an end with no language changed the settings: %q, %v", cfg.InterfaceLanguage, err)
	}
}

// A brain whose owner speaks Bulgarian, with no page language chosen, is
// read in Bulgarian by a wizard opened again, as by the main page.
func TestAWizardOpenedAgainFollowsTheSpokenLanguage(t *testing.T) {
	t.Setenv(config.InterfaceLanguageSetting, "")
	t.Setenv("BRAIN_LANGUAGE", "")

	server, envPath := startServer(t)

	if err := os.WriteFile(envPath, []byte("BRAIN_LANGUAGE=bg\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if state := getJSON(t, server.URL()+"/state"); state["language"] != "bg" {
		t.Fatalf("language %v, want bg", state["language"])
	}

	if err := os.WriteFile(envPath, []byte("BRAIN_LANGUAGE=bg\n"+config.InterfaceLanguageSetting+"=en\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if state := getJSON(t, server.URL()+"/state"); state["language"] != "en" {
		t.Fatalf("the chosen page language does not win: %v", state["language"])
	}
}

/*
 * The page has the switch on every step (it stands above them), decides its
 * language the way the main page does, and is served with the table in it.
 */
func TestThePageCarriesTheSwitchAndTheTable(t *testing.T) {
	for _, want := range []string{
		`data-language-choice="bg"`, `data-language-choice="en"`,
		`const LANGUAGE_KEY = "pn-language"`,
		`(navigator.language || "").toLowerCase().startsWith("bg")`,
		`post("/language", {language: next})`,
		`post("/done", {language: lang})`,
		`"w.next":["Next","Напред"]`,
	} {
		if !strings.Contains(setupPage, want) {
			t.Errorf("the page does not have %s", want)
		}
	}

	if strings.Contains(setupPage, "/*WIZARD-STRINGS*/") {
		t.Error("the table was not written into the page")
	}

	// Above the steps, outside every one of them.
	if at, steps := strings.Index(setupPage, `class="lang"`), strings.Index(setupPage, `id="steps"`); at < 0 || at > steps {
		t.Errorf("the switch is not above the steps (%d, %d)", at, steps)
	}

	server, _ := startServer(t)

	resp, err := httpGet(server.URL() + "/")
	if err != nil || !strings.Contains(resp, `"Напред"`) {
		t.Fatalf("the served page has no Bulgarian: %v", err)
	}
}

/*
 * The page says in Bulgarian exactly what the tests read the table with:
 * its few lines of script are run in node over the sentences the program
 * writes, and each answer is compared with inBulgarian's.
 */
func TestThePageAndTheProgramSayTheSameBulgarian(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on this machine to run the page's script with")
	}

	start := strings.Index(setupPage, "// [words]")
	end := strings.Index(setupPage, "// [/words]")
	table := strings.Index(setupPage, "const TABLE = ")

	if start < 0 || end < start || table < 0 {
		t.Fatal("the page's words are not where the test reads them")
	}

	tableLine := setupPage[table : table+strings.Index(setupPage[table:], "\n")]

	samples := []string{
		"answering at http://127.0.0.1:11434",
		"Downloading the language model",
		"Downloading qwen2.5-coder:7b",
		"Installing Voice (speaking)",
		"Failed: exit status 1",
		"Stopped at step 2 of 3. Nothing after this was attempted.",
		"9 of 10 places",
		"llama3.2:3b answered in 12s",
		"it will answer but not remember: Ollama is not running, and it is what runs a model on this machine",
		"12 working, 20 seats of which 8 empty · 427 jobs to hire from",
		"12 working, 20 seats of which 8 empty · 427 jobs to hire from · ESCO and O*NET downloaded, read in when it opens",
		"Researcher: the web is closed while privacy is private, Godot is not installed",
		"/usr/lib: system libraries, installed by apt",
		"Cannot write to /root/x. Pick somewhere inside your own folders, or choose a drive above.",
		"pulling manifest",
		"  12MB of 1.5GB",
		"0.34.0 · 0.40.17 available",
		"json: cannot unmarshal number into Go value of type struct",
		"Game developer: Godot is not installed · Researcher: the web is closed while privacy is private · Marketing specialist: the web is closed while privacy is private, nothing here can make a picture",
		"Ollama",
		"Saved.",
	}

	for _, pair := range everySaid() {
		if !strings.Contains(pair[0], "{") {
			samples = append(samples, pair[0])
		}
	}

	asked, _ := json.Marshal(samples)

	script := tableLine + "\nlet lang = \"bg\";\nfunction fill(text){ return text; }\n" +
		setupPage[start:end] +
		"\nconsole.log(JSON.stringify(" + string(asked) + ".map(S)));\n"

	file := filepath.Join(t.TempDir(), "words.js")
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(node, file).CombinedOutput()
	if err != nil {
		t.Fatalf("the page's script did not run: %v\n%s", err, out)
	}

	var said []string
	if err := json.Unmarshal(out, &said); err != nil || len(said) != len(samples) {
		t.Fatalf("the page's answers: %v\n%s", err, out)
	}

	for i, sample := range samples {
		want, _ := inBulgarian(sample)

		if said[i] != want {
			t.Errorf("%q: the page says %q, the program %q", sample, said[i], want)
		}
	}

	// And a line a tool printed is left exactly as it came.
	if got, known := inBulgarian("pulling manifest"); known || got != "pulling manifest" {
		t.Errorf("a tool's line was changed: %q", got)
	}
}

func httpGet(url string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)

	return string(body), err
}

/*
 * What saving the name said is shown at once. It used to be drawn inside
 * the form, which is not drawn again while somebody is in it: a name that
 * was refused (too long) said nothing until the person left the field.
 */
func TestWhatSavingTheNameSaidIsShownAtOnce(t *testing.T) {
	step := stepHTML(t, "name")
	form := strings.Index(step, `id="name-form"`)
	said := strings.Index(step, `id="name-said"`)

	if form < 0 || said < form {
		t.Fatalf("what saving said has no place of its own after the form (%d, %d)", form, said)
	}

	save := setupPage[strings.Index(setupPage, "async function saveIdentity(){"):]
	save = save[:strings.Index(save, "\n}\n")]

	if !strings.Contains(save, "drawIdentitySaid();") {
		t.Error("saving does not show what it said")
	}

	if !strings.Contains(setupPage, `said.textContent = S(identitySaid);`) {
		t.Error("what saving said is not said in the language of the page")
	}
}
