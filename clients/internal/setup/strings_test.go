package setup

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/proof"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/preflight"
)

/*
 * The wizard is read in Bulgarian as well as in English (1.6, plan item 9).
 *
 * Until now setup had no Bulgarian at all. These tests hold what a person
 * can read there to both languages: the page's own sentences, what the
 * program says to the page, and the program's own lines in the install log.
 */

var (
	cyrillic = regexp.MustCompile(`\p{Cyrillic}`)
	dashes   = regexp.MustCompile("[–—]")
	braces   = regexp.MustCompile(`\{[a-z]+\}`)
)

/*
 * namesOnly are the entries that read the same in both languages because
 * they are names: of a model family, a company's model, a catalogue.
 */
var namesOnly = map[string]bool{
	"Mistral": true, "Gemma": true, "Grok.": true, "Ollama": true,
	"ESCO {version}, {language}": true, "O*NET {version}": true,
}

// everyPair is the whole table: the named sentences and the said ones.
func everyPair() map[string][2]string {
	all := map[string][2]string{}

	for key, pair := range wizardKeyed {
		all[key] = pair
	}

	for _, pair := range everySaid() {
		all["said: "+pair[0]] = pair
	}

	return all
}

func TestEveryWizardSentenceIsInBothLanguages(t *testing.T) {
	if len(wizardKeyed) < 150 || len(everySaid()) < 200 {
		t.Fatalf("the table is not all here: %d named, %d said", len(wizardKeyed), len(everySaid()))
	}

	seen := map[string]bool{}

	for _, pair := range everySaid() {
		if seen[pair[0]] {
			t.Errorf("said twice: %q", pair[0])
		}

		seen[pair[0]] = true
	}

	for key, pair := range everyPair() {
		en, bg := pair[0], pair[1]

		if strings.TrimSpace(en) == "" || strings.TrimSpace(bg) == "" {
			t.Errorf("%s: a language is missing: %q / %q", key, en, bg)

			continue
		}

		if namesOnly[en] {
			continue
		}

		if !cyrillic.MatchString(bg) {
			t.Errorf("%s: English only: %q / %q", key, en, bg)
		}

		if cyrillic.MatchString(en) {
			t.Errorf("%s: the English is not English: %q", key, en)
		}

		// The same values on both sides, each as often as on the other.
		want, got := braces.FindAllString(en, -1), braces.FindAllString(bg, -1)
		sort.Strings(want)
		sort.Strings(got)

		if strings.Join(want, " ") != strings.Join(got, " ") {
			t.Errorf("%s: the values differ: %v in English, %v in Bulgarian", key, want, got)
		}
	}
}

/*
 * latinAllowed are the Latin words a Bulgarian sentence of the wizard may
 * carry: names of programs, models, companies, formats and commands, and
 * the units people write in Latin letters.
 */
var latinAllowed = map[string]bool{}

func init() {
	for _, word := range strings.Fields(`PN Scripts Assistant Ollama API GB MB KB TB llama qwen vision code
		Mistral Gemma Grok Claude GPT Gemini LM Studio vLLM cpp LocalAI OpenAI Google SSH env Amazon Azure
		Kubernetes Docker npm git pem key p12 pfx GnuPG pass Postgres MySQL etc shadow Godot whisper ESCO
		NET apt http https ask granted important everything private research open bg en bash models
		download ggml model sh small piper godot4 PDF sudo install espeak ng poppler utils ffmpeg
		wireguard tools wireplumber pipewire bin Linux godotengine org local cli PATH esco ec europa eu
		CSV onetcenter com ollama xdotool s O p txt godot`) {
		latinAllowed[word] = true
	}
}

var latinWord = regexp.MustCompile(`[A-Za-z]+`)

func TestNoDashAndNoEnglishOnTheBulgarianWizard(t *testing.T) {
	for key, pair := range everyPair() {
		if dashes.MatchString(pair[0]) || dashes.MatchString(pair[1]) {
			t.Errorf("%s: a dash in what the wizard says: %q / %q", key, pair[0], pair[1])
		}

		if namesOnly[pair[0]] {
			continue
		}

		for _, word := range latinWord.FindAllString(braces.ReplaceAllString(pair[1], " "), -1) {
			if !latinAllowed[word] {
				t.Errorf("%s: %q is left in English in the Bulgarian: %q", key, word, pair[1])
			}
		}
	}

	// The page itself, the way a person meets it: every string of its
	// script and its markup, outside the comments.
	for line, literal := range pageLiterals(t) {
		if dashes.MatchString(literal) {
			t.Errorf("page.go:%d: a dash in what the page says: %s", line, literal)
		}
	}

	markup := regexp.MustCompile(`(?s)<!--.*?-->|<script.*?</script>|<style.*?</style>`).ReplaceAllString(pageSource, "")

	if dashes.MatchString(markup) {
		t.Errorf("a dash in the markup of the page")
	}
}

// pageScript is the page's own script, without its comments, lines kept.
func pageScript(t *testing.T) string {
	t.Helper()

	start := strings.Index(pageSource, "<script>")
	end := strings.Index(pageSource, "</script>")

	if start < 0 || end < start {
		t.Fatal("the page has no script")
	}

	blank := func(s string) string { return strings.Repeat("\n", strings.Count(s, "\n")) }

	src := strings.Repeat("\n", strings.Count(pageSource[:start], "\n")) + pageSource[start:end]
	src = regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllStringFunc(src, blank)
	src = regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(src, "")

	return src
}

// pageLiterals are the double-quoted strings of the page's script, by the
// line of the page they are on.
func pageLiterals(t *testing.T) map[int]string {
	t.Helper()

	src := pageScript(t)
	out := map[int]string{}

	for _, m := range regexp.MustCompile(`"((?:[^"\\\n]|\\.)*)"`).FindAllStringSubmatchIndex(src, -1) {
		out[strings.Count(src[:m[0]], "\n")+1] += src[m[2]:m[3]] + "\x00"
	}

	return out
}

/*
 * Nothing the page says of its own is in English only: a string of its
 * script that reads as words is either a sentence the table knows whole
 * (and so says in Bulgarian), or one of the few things that are not for
 * reading.
 */
func TestThePageSaysNothingOfItsOwnInEnglishOnly(t *testing.T) {
	notForReading := map[string]bool{
		"button[data-language-choice]":      true,
		".card.working, .model-row.working": true,
		"ghost pick":                        true,
		"ghost linky-btn":                   true,
		"sub group-note":                    true,
		"sub group-note models-room":        true,
		"sub prog-note":                     true,
		"tag quiet":                         true,
		"tag warn":                          true,
		"prog-bar unknown":                  true,
		"0 0 124px":                         true,
		"[data-i18n]":                       true,
		"application/json":                  true,
		"http://localhost:1234/v1":          true,
		"ghost hear":                        true,
		"model-row":                         true,
		"card ":                             true,
		"ghost pick chosen":                 true,
		" chosen":                           true,
		" here":                             true,
		" rec":                              true,
		" ov-strong":                        true,
		"tick-row ":                         true,
		"choice":                            true,
		"Anthropic":                         true,
		"OpenAI":                            true,
		"OpenRouter":                        true,
		"Assistant":                         true,
		"Chat model":                        true, // a part's name, compared, never shown
		"Voice (speaking)":                  true, // the same
		"Content-Type":                      true,
	}

	words := regexp.MustCompile(`[A-Za-z]{2,}[ ,]+[A-Za-z]{2,}`)
	whole := map[string]bool{}

	for _, pair := range everySaid() {
		whole[pair[0]] = true
	}

	for line, literals := range pageLiterals(t) {
		for _, literal := range strings.Split(strings.TrimSuffix(literals, "\x00"), "\x00") {
			text := strings.ReplaceAll(literal, `\"`, `"`)

			if !words.MatchString(text) || whole[text] || notForReading[text] {
				continue
			}

			t.Errorf("page.go:%d: the page says this in English only: %q", line, text)
		}
	}
}

// Every sentence the page asks for by name is in the table, and every
// named sentence is asked for: none is missing and none is left behind.
func TestEveryNamedSentenceIsAskedForAndThere(t *testing.T) {
	asked := map[string]bool{}

	for _, m := range regexp.MustCompile(`"((?:w|step)\.[a-zA-Z0-9.]*[a-zA-Z0-9])"`).FindAllStringSubmatch(pageSource, -1) {
		asked[m[1]] = true
	}

	// Asked for with a part of the name that is decided as the page runs.
	for _, prefix := range []string{"step.", "w.mode.", "w.tick.", "w.mark."} {
		if !strings.Contains(pageSource, `"`+prefix+`"`) && prefix != "w.mark." {
			t.Errorf("the page no longer asks for %s", prefix)
		}

		for key := range wizardKeyed {
			if strings.HasPrefix(key, prefix) {
				asked[key] = true
			}
		}
	}

	for key := range asked {
		if _, found := wizardKeyed[key]; !found {
			t.Errorf("the page asks for %q, which the table does not have", key)
		}
	}

	for key := range wizardKeyed {
		if !asked[key] {
			t.Errorf("%q is in the table and nothing asks for it", key)
		}
	}

	// A title or a label in the markup is said through the table.
	markup := regexp.MustCompile(`(?s)<!--.*?-->|<script.*?</script>|<style.*?</style>`).ReplaceAllString(pageSource, "")

	for _, tag := range regexp.MustCompile(`(?s)<[a-z][^>]*>`).FindAllString(markup, -1) {
		tag = strings.Join(strings.Fields(tag), " ")

		if strings.Contains(tag, ` title="`) && !strings.Contains(tag, "data-i18n-title=") {
			t.Errorf("a title with nothing to say it in Bulgarian: %s", tag)
		}

		if strings.Contains(tag, ` placeholder="`) {
			t.Errorf("a placeholder with nothing to say it in Bulgarian: %s", tag)
		}

		if strings.Contains(tag, `aria-label="`) && !strings.Contains(tag, "data-i18n-label=") &&
			!strings.Contains(tag, `aria-label="PN Scripts Assistant"`) {
			t.Errorf("a label with nothing to say it in Bulgarian: %s", tag)
		}
	}

	// And no words stand in the markup itself: they would be English only.
	text := regexp.MustCompile(`(?s)<[^>]*>`).ReplaceAllString(markup, "\n")

	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)

		if line == "" || line == "PN Scripts Assistant" || line == "БГ" || line == "EN" {
			continue
		}

		t.Errorf("words in the markup that the table does not say: %q", line)
	}
}

// mustBeBulgarian fails when the wizard cannot say text in Bulgarian.
func mustBeBulgarian(t *testing.T, where, text string) {
	t.Helper()

	if strings.TrimSpace(text) == "" {
		return
	}

	said, known := inBulgarian(text)

	if !known {
		t.Errorf("%s: the wizard has no Bulgarian for %q", where, text)

		return
	}

	// A catalogue and its version are a name and numbers in any language.
	if strings.HasPrefix(text, "ESCO value") || strings.HasPrefix(text, "O*NET value") {
		return
	}

	if !cyrillic.MatchString(said) && !namesOnly[text] {
		t.Errorf("%s: %q is said as %q", where, text, said)
	}
}

/*
 * What other packages hand the wizard has a Bulgarian in its table: the
 * parts and their reasons, the models of setup's list, what may leave, the
 * protected places, the paid services, the voices, the spoken languages.
 */
func TestEverythingTheProgramSaysToTheWizardHasBulgarian(t *testing.T) {
	// Names of programs and packages the checks report as they are.
	programs := map[string]bool{
		"webkit2gtk-4.1": true, "xdotool": true, "pdftotext": true, "ffmpeg": true,
		"wireguard-tools": true, "wpctl, pw-play": true,
	}

	for _, r := range preflight.Requirements() {
		mustBeBulgarian(t, "part "+r.Name, r.Name)
		mustBeBulgarian(t, "why "+r.Name, r.Why)
		mustBeBulgarian(t, "without "+r.Name, r.Consequence)
		mustBeBulgarian(t, "hint "+r.Name, r.ManualHint)

		if strings.Contains(r.Size, " ") {
			mustBeBulgarian(t, "size "+r.Name, r.Size)
		}

		if where := r.Location(); strings.Contains(where, " ") {
			mustBeBulgarian(t, "where "+r.Name, where)
		}
	}

	for _, result := range preflight.Check() {
		if result.Detail == "" || programs[result.Detail] || !strings.Contains(result.Detail, " ") {
			continue
		}

		// A version beside a newer one is numbers; everything else is words.
		mustBeBulgarian(t, "detail of "+result.Requirement.Name, result.Detail)
	}

	for _, detail := range []string{
		"installed", "needs Ollama first", "piper (neural)", "only half of it is here",
		"piper (neural), with voices an older version installed",
		"answering at http://127.0.0.1:11434", "whisper-cli is here but has no speech model",
		"0.34.0 · 0.40.17 available",
	} {
		mustBeBulgarian(t, "detail", detail)
	}

	for _, hw := range []preflight.Hardware{
		{CPUCores: 2, RAMGB: 4}, {CPUCores: 4, RAMGB: 8}, {CPUCores: 4, RAMGB: 16},
		{CPUCores: 8, RAMGB: 32}, {CPUCores: 8, RAMGB: 64, HasGPU: true, GPUName: "a card"},
	} {
		for _, o := range preflight.ModelOptions(hw) {
			mustBeBulgarian(t, "label of "+o.Model, o.Label)
			mustBeBulgarian(t, "speed of "+o.Model, o.SpeedNote)
		}
	}

	for _, mode := range []llm.Mode{llm.ModePrivate, llm.ModeResearch, llm.ModeOpen} {
		d := mode.Describe()

		mustBeBulgarian(t, "privacy "+string(mode), d.Summary)
		mustBeBulgarian(t, "privacy "+string(mode), d.Detail)

		if pair, found := wizardKeyed["w.mode."+string(mode)]; !found || !cyrillic.MatchString(pair[1]) {
			t.Errorf("the mode %s has no name in Bulgarian", mode)
		}
	}

	for _, rule := range protect.BuiltIn {
		mustBeBulgarian(t, "rule "+rule.ID, rule.What)
		mustBeBulgarian(t, "rule "+rule.ID, rule.Why)
	}

	for _, svc := range llm.Services() {
		mustBeBulgarian(t, "service "+svc.ID, svc.Note)

		if svc.ID == "custom" {
			mustBeBulgarian(t, "service "+svc.ID, svc.Name)
			mustBeBulgarian(t, "service "+svc.ID, svc.Where)
		}
	}

	for _, v := range voiceChoices() {
		mustBeBulgarian(t, "voice "+v.Kind, v.Name)
		mustBeBulgarian(t, "voice "+v.Kind, v.Detail)
	}

	mustBeBulgarian(t, "voice", "arrives with Voice (speaking)")
	mustBeBulgarian(t, "language", spokenLanguages()[0].Name)

	for _, m := range regexp.MustCompile(`(?:name|means): "((?:[^"\\]|\\.)*)"`).FindAllStringSubmatch(pageSource, -1) {
		mustBeBulgarian(t, "how much it asks", strings.ReplaceAll(m[1], `\"`, `"`))
	}
}

// sample stands in for a value in a line the program writes with one.
var verb = regexp.MustCompile(`%(?:\.\d+)?[sdvqf]|%\[\d\][sdvq]`)

// literalsOf are the string literals of a Go file that read as words, with
// what is joined by + put together, by where they stand.
func literalsOf(t *testing.T, file string, only func(call string) bool) map[string]string {
	t.Helper()

	fset := token.NewFileSet()

	parsed, err := parser.ParseFile(fset, file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	var whole func(e ast.Expr) (string, bool)

	whole = func(e ast.Expr) (string, bool) {
		switch v := e.(type) {
		case *ast.BasicLit:
			if v.Kind != token.STRING {
				return "", false
			}

			s, err := strconv.Unquote(v.Value)

			return s, err == nil
		case *ast.BinaryExpr:
			if v.Op != token.ADD {
				return "", false
			}

			left, okLeft := whole(v.X)
			right, okRight := whole(v.Y)

			switch {
			case okLeft && okRight:
				return left + right, true
			case okLeft:
				return left + "%s", true
			case okRight:
				return "%s" + right, true
			}
		case *ast.ParenExpr:
			return whole(v.X)
		}

		return "", false
	}

	out := map[string]string{}
	inside := map[ast.Node]bool{}

	take := func(e ast.Expr) {
		if inside[e] {
			return
		}

		if s, ok := whole(e); ok {
			out[fset.Position(e.Pos()).String()] = s

			ast.Inspect(e, func(n ast.Node) bool {
				if n != nil {
					inside[n] = true
				}

				return true
			})
		}
	}

	ast.Inspect(parsed, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.CallExpr:
			name := ""

			if sel, ok := v.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok {
					name = pkg.Name + "." + sel.Sel.Name
				}
			}

			if only != nil && !only(name) {
				return true
			}

			for _, arg := range v.Args {
				take(arg)
			}
		case *ast.BinaryExpr, *ast.BasicLit:
			if only == nil {
				take(v.(ast.Expr))
			}
		}

		return true
	})

	return out
}

// asWritten is a line with its values filled in, the way it reaches the page.
func asWritten(format string) string {
	n := 0

	line := verb.ReplaceAllStringFunc(format, func(v string) string {
		n++

		if strings.HasSuffix(v, "d") || strings.HasSuffix(v, "f") {
			return strconv.Itoa(n + 2)
		}

		if strings.HasSuffix(v, "q") {
			return fmt.Sprintf("%q", "value"+strconv.Itoa(n))
		}

		return "value" + strconv.Itoa(n)
	})

	return strings.TrimSpace(line)
}

var readsAsWords = regexp.MustCompile(`[A-Za-z]{2,} [a-z]{2,}`)

/*
 * Every sentence the wizard's own Go writes for a person (a refusal, a
 * check of the last step, the name of what is installing, a line of the
 * install log) is one the table can say in Bulgarian. Read from the source,
 * so a sentence added later without its Bulgarian fails here.
 */
func TestEverySentenceOfSetupsOwnHasBulgarian(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}

	/*
	 * Not for the page: what a program asking wrongly is told (guard.go and
	 * the "bad request" answers), what is written in a terminal after the
	 * window has closed (rollback.go), the brief a model is given
	 * (welcome.go), lines of the settings file, and the sample a voice
	 * speaks, which is said in the voice's own language.
	 */
	notForThePage := map[string]bool{
		"guard.go": true, "rollback.go": true, "welcome.go": true,
		"page.go": true, "strings.go": true, "strings_shared.go": true,
	}

	notSentences := []string{
		"bad request", "ollama list", "Hello. I am ", "APP_NAME=", "# ",
		"application/json", "text/html", "Content-Type", "a short line",
		"this changes something", "sudo apt", "ollama pull",
		"dial tcp", "not found", "connection refused", "context deadline exceeded",
	}

	checked := 0

	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || notForThePage[file] {
			continue
		}

		for where, literal := range literalsOf(t, file, nil) {
			// A part of a line that goes after others begins with the dot
			// between them, which the page takes as the end of the one before.
			line := strings.TrimSpace(strings.TrimPrefix(asWritten(literal), "·"))

			if !readsAsWords.MatchString(line) {
				continue
			}

			skip := false

			for _, not := range notSentences {
				if strings.Contains(literal, not) {
					skip = true
				}
			}

			if skip {
				continue
			}

			// "[2 of 3] Installing Ollama" is a heading of the log, which
			// the page leaves out of what it says under the bar.
			if strings.HasPrefix(line, "[") {
				continue
			}

			checked++

			mustBeBulgarian(t, where, line)
		}
	}

	if checked < 60 {
		t.Fatalf("only %d sentences were found in setup's own code: the reading is broken", checked)
	}
}

/*
 * The installers write their own lines into the log, and the last of them
 * is what the page says under the bar while an install runs. Each is said
 * in Bulgarian there. What a tool prints (apt, cmake, ollama pull) is left
 * as the tool printed it.
 */
func TestEveryLineOfTheInstallersHasBulgarian(t *testing.T) {
	checked := 0

	for _, name := range []string{"install_parts.go", "install_catalogues.go", "ollama_keep.go", "fetch.go", "pinned.go"} {
		file := filepath.Join("..", "preflight", name)

		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}

		lines := literalsOf(t, file, func(call string) bool {
			return call == "fmt.Fprintf" || call == "fmt.Fprintln" || call == "fmt.Fprint"
		})

		for where, literal := range lines {
			line := asWritten(literal)

			// A command as it is run, and a bare value.
			if strings.HasPrefix(line, "$") || !readsAsWords.MatchString(line) {
				continue
			}

			// How much of a download has arrived: amounts, as fetch.go writes them.
			if line == "value1 of value2" {
				line = "12MB of 1.5GB"
			}

			checked++

			mustBeBulgarian(t, where, line)
		}
	}

	if checked < 30 {
		t.Fatalf("only %d lines of the installers were found: the reading is broken", checked)
	}
}

/*
 * The sentences the main page already says in Bulgarian are said here word
 * for word the same: a part must not be called one thing in setup and
 * another in the program it sets up.
 */
func TestTheWizardSaysWhatTheMainPageSays(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "brain", "server", "assets", "js", "i18n.js"))
	if err != nil {
		t.Fatal(err)
	}

	// The page's strings with what is joined by + put together.
	js := regexp.MustCompile(`'\s*\+\s*'`).ReplaceAllString(string(raw), "")
	js = strings.ReplaceAll(js, `\'`, `'`)

	if len(sharedWithTheMainPage) < 90 {
		t.Fatalf("only %d shared sentences", len(sharedWithTheMainPage))
	}

	for _, pair := range sharedWithTheMainPage {
		if !strings.Contains(js, "'"+pair[0]+"'") {
			t.Errorf("the main page no longer says %q", pair[0])
		}

		if !strings.Contains(js, "'"+pair[1]+"'") {
			t.Errorf("the main page says %q differently from %q", pair[0], pair[1])
		}
	}
}

// The program's own proofreader finds no slip in the Bulgarian.
func TestTheBulgarianOfTheWizardHasNoSlips(t *testing.T) {
	keys := []string{}
	all := everyPair()

	for key := range all {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	for _, key := range keys {
		// Values in braces are not words; a name stands in for each.
		text := braces.ReplaceAllString(all[key][1], "12")

		// A fragment the page puts after other words begins small.
		if strings.HasPrefix(text, " ") || strings.HasPrefix(text, ",") {
			continue
		}

		for _, finding := range proof.Check(text, "bg") {
			// "причината, поради която": the comma stands before the
			// preposition, where it belongs, and the rule looks for it
			// straight before the pronoun.
			if finding.Rule == "comma_before_clause" && prepositionBefore.MatchString(text) {
				continue
			}

			t.Errorf("%s: %q: %+v", key, all[key][1], finding)
		}
	}
}

var prepositionBefore = regexp.MustCompile(`, (поради|върху|пред|в|с|на|за|от|до|при|след|без|към) (който|която|което|които|какъвто)`)

/*
 * How many sentences the wizard has and how many of them have both
 * languages, said in one line: scripts/benchmark.sh reads it for its
 * measure of how much of the interface is in Bulgarian, so the number in
 * the document is counted by the table itself and not by hand.
 */
func TestTheWizardCountsItsSentences(t *testing.T) {
	all, both := 0, 0

	count := func(pair [2]string) {
		all++

		if strings.TrimSpace(pair[0]) != "" && strings.TrimSpace(pair[1]) != "" {
			both++
		}
	}

	for _, pair := range wizardKeyed {
		count(pair)
	}

	for _, pair := range everySaid() {
		count(pair)
	}

	if all == 0 || both != all {
		t.Errorf("%d of %d sentences have both languages", both, all)
	}

	t.Logf("wizard: %d of %d (%.1f %%); %d the page's own, %d the program says to it", both, all,
		100*float64(both)/float64(all), len(wizardKeyed), len(everySaid()))
}
