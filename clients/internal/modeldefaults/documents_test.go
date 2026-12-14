package modeldefaults_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/proof"
	"pn-scripts-assistant/internal/brain/skills"
	"pn-scripts-assistant/internal/modeldefaults"
)

// page is a document of the repository as one line: the pages are wrapped,
// so one space stands for any run of spaces and line breaks.
func page(t *testing.T, name string) string {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("..", "..", "..", name))
	if err != nil {
		t.Fatal(err)
	}

	return strings.Join(strings.Fields(string(raw)), " ")
}

/*
 * The pages that tell a person which models they will get name the table's,
 * with the table's sizes, for every class of computer.
 *
 * README and the installing guide (in English and in Bulgarian) each wrote
 * the models out by hand. A row changed in the table would have left three
 * pages promising a download nobody gets any more.
 */
func TestThePagesNameTheTablesModels(t *testing.T) {
	for _, p := range []struct {
		name string
		size func(gb float64) string
	}{
		{"README.md", func(gb float64) string { return fmt.Sprintf("%.1f GB", gb) }},
		{filepath.Join("docs", "guide", "installing.md"), func(gb float64) string { return fmt.Sprintf("%.1f GB", gb) }},
		// A Bulgarian page writes the decimal comma.
		{filepath.Join("docs", "guide", "installing.bg.md"), func(gb float64) string {
			return strings.Replace(fmt.Sprintf("%.1f GB", gb), ".", ",", 1)
		}},
	} {
		text := page(t, p.name)

		for _, class := range modeldefaults.Classes() {
			d := modeldefaults.For(class)

			if !strings.Contains(text, "`"+d.Chat+"`") {
				t.Errorf("%s does not name %s, the model a %s computer gets", p.name, d.Chat, class)
			}

			if size := p.size(d.ChatGB); !strings.Contains(text, size) {
				t.Errorf("%s does not say %s, the download of %s", p.name, size, d.Chat)
			}

			if !strings.Contains(text, "`"+d.Embedder+"`") {
				t.Errorf("%s does not name %s, the memory model of a %s computer", p.name, d.Embedder, class)
			}
		}

		// The table writes the size as setup says it ("1.2GB").
		gb, err := strconv.ParseFloat(strings.TrimSuffix(modeldefaults.Unknown().EmbedderSize, "GB"), 64)
		if err != nil {
			t.Fatalf("the size of the memory model is written %q", modeldefaults.Unknown().EmbedderSize)
		}

		if size := p.size(gb); !strings.Contains(text, size) {
			t.Errorf("%s does not say %s, the download of %s", p.name, size, modeldefaults.DocumentEmbedder)
		}
	}
}

/*
 * README says of a new install what the settings make of one.
 *
 * Found by the comparison of 14.12.2026: the privacy part said that 1.6 asks
 * before it acts, "What it does" and "Talking to it" still said it acts
 * without stopping to ask, the head said "Version 1.0" at 1.5.0, and the
 * number of built-in skills was the one of a release before. Asking first
 * is what this program is chosen for, so the page may not say the opposite
 * anywhere.
 */
func TestTheReadmeSaysWhatANewInstallDoes(t *testing.T) {
	text := page(t, "README.md")
	d := config.Default()

	for _, row := range []string{
		"| `BRAIN_FREEDOM` | `" + d.Freedom + "` |",
		"| `BRAIN_PRIVACY` | `" + d.Privacy + "` |",
	} {
		if !strings.Contains(text, row) {
			t.Errorf("README's table of settings has no row %q", row)
		}
	}

	if d.Freedom != "everything" {
		low := strings.ToLower(text)

		for _, said := range []string{
			"without stopping to confirm",
			"without stopping to ask",
			"the default *act freely*",
		} {
			if strings.Contains(low, said) {
				t.Errorf("a new install asks (%s), and README still says %q", d.Freedom, said)
			}
		}
	}

	// The built-in skills, counted.
	pack, err := skills.Pack()
	if err != nil {
		t.Fatal(err)
	}

	said := regexp.MustCompile(`(\d+) built-in skills`).FindAllStringSubmatch(text, -1)
	if len(said) == 0 {
		t.Error("README no longer says how many skills are built in")
	}

	for _, m := range said {
		if m[1] != strconv.Itoa(len(pack)) {
			t.Errorf("README says %s built-in skills; %d are built in", m[1], len(pack))
		}
	}
}

/*
 * README's head names no version older than the one in VERSION.
 *
 * It said "Version 1.0" through five minor releases. The head need not name
 * a version at all (VERSION and the changelog do), and one ahead of VERSION
 * is what a page written before the release says; only one behind is wrong.
 */
func TestTheReadmesHeadNamesNoOlderVersion(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "VERSION"))
	if err != nil {
		t.Fatal(err)
	}

	now := regexp.MustCompile(`^(\d+)\.(\d+)`).FindStringSubmatch(strings.TrimSpace(string(raw)))
	if now == nil {
		t.Fatalf("VERSION reads %q", raw)
	}

	head, _, _ := strings.Cut(page(t, "README.md"), " ## ")

	for _, m := range regexp.MustCompile(`\bVersion (\d+)\.(\d+)`).FindAllStringSubmatch(head, -1) {
		if older(m[1], m[2], now[1], now[2]) {
			t.Errorf("README's head says Version %s.%s; VERSION is %s.%s", m[1], m[2], now[1], now[2])
		}
	}
}

// older is whether major.minor a comes before major.minor b.
func older(aMajor, aMinor, bMajor, bMinor string) bool {
	am, _ := strconv.Atoi(aMajor)
	an, _ := strconv.Atoi(aMinor)
	bm, _ := strconv.Atoi(bMajor)
	bn, _ := strconv.Atoi(bMinor)

	return am < bm || (am == bm && an < bn)
}

/*
 * The comparison with other assistants says the same in both languages
 * where it counts, and its Bulgarian reads clean to the program's own
 * proofreader, as the Bulgarian guides must (proof.TestTheBulgarianGuidesHaveNoSlips).
 *
 * It is the page a person reads before choosing, so it names the models and
 * the numbers the program really has, and it may not claim that this is the
 * only assistant in Bulgarian: three of the five it is compared with ship a
 * Bulgarian translation.
 */
func TestTheComparisonIsHeldToTheProgram(t *testing.T) {
	pack, err := skills.Pack()
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ name, skills string }{
		{filepath.Join("docs", "comparison.md"), strconv.Itoa(len(pack)) + " built-in skills"},
		{filepath.Join("docs", "comparison.bg.md"), strconv.Itoa(len(pack)) + " вградени умения"},
	} {
		text := page(t, c.name)

		if !strings.Contains(text, c.skills) {
			t.Errorf("%s does not say %q", c.name, c.skills)
		}
	}

	for _, name := range []string{"README.md", filepath.Join("docs", "comparison.md"), filepath.Join("docs", "comparison.bg.md")} {
		low := strings.ToLower(page(t, name))

		for _, claim := range []string{
			"only assistant in bulgarian", "first assistant in bulgarian", "the only one in bulgarian",
			"единственият асистент на български", "първият асистент на български",
		} {
			if strings.Contains(low, claim) {
				t.Errorf("%s claims %q; other assistants have a Bulgarian translation", name, claim)
			}
		}
	}

	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "comparison.bg.md"))
	if err != nil {
		t.Fatal(err)
	}

	text := string(raw)

	for _, f := range proof.Check(text, "bg") {
		from, to := max(0, f.At-40), min(len(text), f.At+f.Length+40)
		t.Errorf("comparison.bg.md: %s %q in %q", f.Rule, f.Found, strings.ToValidUTF8(text[from:to], ""))
	}
}
