package protect

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

/*
 * C of review pass 12: a folder and a short path in it are one place, and one
 * yes is enough. It is kept for that place and not for ".env" anywhere.
 */
func TestAFolderAndAShortPathAreOneQuestion(t *testing.T) {
	root := fresh(t)
	base := t.TempDir()
	project, other := filepath.Join(base, "project"), filepath.Join(base, "other")

	for _, dir := range []string{project, other, filepath.Join(base, ".ssh"), filepath.Join(project, "secrets")} {
		os.MkdirAll(dir, 0o755)
	}

	call := func(dir, path string) json.RawMessage {
		raw, _ := json.Marshal(map[string]string{"dir": dir, "path": path})

		return raw
	}

	for path, want := range map[string]string{
		".env": filepath.Join(project, ".env"), "secrets/.env": filepath.Join(project, "secrets", ".env"), "./.env.local": filepath.Join(project, ".env.local"),
		"../.ssh/config": filepath.Join(base, ".ssh", "config"), "secrets/../x.pem": filepath.Join(project, "x.pem"),
	} {
		Use(Choices{})

		held, ask := Met(call(project, path))
		if !ask || held.Path != want {
			t.Errorf("%s: asked %v about %q, want %q", path, ask, held.Path, want)

			continue
		}

		remember, once := held.Yes(held.Explain("Read", "en"))
		if strings.Join(remember, "|") != want || len(once) != 0 {
			t.Errorf("%s: remembered %v, once %v", path, remember, once)
		}

		Learn(root, want)

		if held, ask := Met(call(project, path)); ask {
			t.Errorf("%s: asked again, about %q", path, held.Path)
		}

		// "../.ssh/config" is the same place from there.
		if _, ask := Met(call(other, path)); !ask && !strings.HasPrefix(path, "..") {
			t.Errorf("%s: the yes was good in another project", path)
		}
	}

	// With a file of that name where this program runs, the short path may be
	// that one, and it is asked about too.
	Use(Choices{})
	t.Chdir(other)
	os.WriteFile(".env", nil, 0o600)
	Learn(root, filepath.Join(project, ".env"))

	if held, ask := Met(call(project, ".env")); !ask || held.Path != ".env" {
		t.Errorf("asked %v about %q", ask, held.Path)
	}

	// And without a folder there is only the short path.
	raw, _ := json.Marshal(map[string]string{"path": "a/.env"})
	if held, ask := Met(raw); !ask || held.Path != "a/.env" {
		t.Errorf("asked %v about %q", ask, held.Path)
	}
}

// F of review pass 12: a card about another place that begins the same, or one
// where only the tool's own words hold the path, is no question about it.
func TestAYesIsForTheWholeNameOnTheCard(t *testing.T) {
	fresh(t)

	base := t.TempDir()
	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real
	}

	keys, old, link := filepath.Join(base, ".ssh"), filepath.Join(base, ".ssh.old"), filepath.Join(base, "out")
	os.Mkdir(keys, 0o700)
	os.Mkdir(old, 0o700)

	met := func(path string) Meeting {
		t.Helper()

		raw, _ := json.Marshal(map[string]string{"path": path})

		held, ask := Met(raw)
		if !ask {
			t.Fatalf("%s: not asked about", path)
		}

		return held
	}

	good := func(held Meeting, card string) bool {
		remember, once := held.Yes(card)

		return len(remember)+len(once) > 0
	}

	inKeys := met(filepath.Join(keys, "config"))
	long := "Create " + strings.Repeat("a", shortQuestion)

	for _, what := range []string{"Create", "", long, "Always asked (it changes something): Create"} {
		if card := inKeys.Explain(what, "en"); !good(inKeys, card) {
			t.Errorf("a yes to its own card is good for nothing: %s", card)
		}
	}

	for _, card := range []string{
		"Create " + inKeys.Path + ".old", "Create: x" + inKeys.Path, "Create " + inKeys.Path + "/x", "Create a file", met(filepath.Join(keys, "config.pem")).Explain("Create", "en"), met(filepath.Join(keys, "config old")).Explain(long, "en"),
		met(filepath.Join(keys, "other")).Explain("Copy: "+inKeys.Path+".", "en"),
	} {
		if good(inKeys, card) {
			t.Errorf("the yes is good for %s and the card was: %s", inKeys.Path, card)
		}
	}

	// A question of an earlier version gave no reason, and named the place.
	for _, card := range []string{"Create " + inKeys.Path + " (1 byte)", "Read a file: " + inKeys.Path, "Read \"" + inKeys.Path + "\"."} {
		if !good(inKeys, card) {
			t.Errorf("a yes to a card that names the place is good for nothing: %s", card)
		}
	}

	if err := os.Symlink(keys, link); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	if through := met(link); good(through, "Build into "+link) {
		t.Error("the card did not say that it is a link")
	}

	through := met(link)
	card := through.Explain("Build into", "en")

	if !good(through, card) {
		t.Errorf("a yes to its own card is good for nothing: %s", card)
	}

	for _, where := range []string{keys + ".old", keys + " old", keys + "/x"} {
		if other := strings.Replace(card, "It leads to "+keys+".", "It leads to "+where+".", 1); good(through, other) {
			t.Errorf("the link leads to %s and the card was: %s", keys, other)
		}
	}

	if good(through, strings.Replace(card, " It leads to "+keys+".", "", 1)) {
		t.Error("the card did not say where the link leads")
	}
}

/*
 * Finding 11 of review pass 11: a call of 60 000 words beside a folder took
 * more than four times what the words alone take. Compared with itself, so a
 * busy computer changes nothing.
 */
func TestManyWordsBesideAFolderAreReadFast(t *testing.T) {
	fresh(t)

	words := make([]string, 20_000)
	for n := range words {
		words[n] = fmt.Sprintf("word%d", n)
	}

	deep := filepath.Join(t.TempDir(), "a", "b", "c", "d", "e", "f", "g", "h")
	os.MkdirAll(deep, 0o755)

	took := func(folder string) time.Duration {
		raw, _ := json.Marshal(map[string]any{"dir": folder, "words": words})
		best := time.Hour

		for range 3 {
			began := time.Now()

			if held, _, ask := InArguments(raw); ask {
				t.Fatalf("asked about %q", held)
			}

			best = min(best, time.Since(began))
		}

		return best
	}

	alone, beside := took(filepath.Join(deep, "not there")), took(deep)
	t.Logf("%d words: %v alone, %v beside a folder", len(words), alone, beside)

	if beside > 5*alone/2 {
		t.Errorf("%v beside a folder, %v alone", beside, alone)
	}

	// Nothing is missed for it: a link among the names is still followed.
	os.Mkdir(filepath.Join(deep, ".ssh"), 0o700)

	link := filepath.Join(deep, "word19999")
	if err := os.Symlink(filepath.Join(deep, ".ssh"), link); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	raw, _ := json.Marshal(map[string]any{"dir": deep, "words": words})
	if held, _, ask := InArguments(raw); !ask || held != link {
		t.Errorf("a link among the words: asked %v about %q", ask, held)
	}
}

// The notes of review pass 13. 1: a line that begins with a slash is a text all
// the same when what a rule holds is another path in it.
func TestALineOfAScriptIsNotRepeatedOnTheCard(t *testing.T) {
	fresh(t)

	line := "/* " + strings.Repeat("minified ", 300) + "*/ open('/home/me/.ssh/id_rsa')"
	raw, _ := json.Marshal(map[string]string{"content": line, "path": "/x/a.js"})

	held, ask := Met(raw)
	if card := held.Explain("Create /x/a.js", "en"); !ask || len(card) > 400 || !strings.Contains(card, "the text mentions") {
		t.Errorf("asked %v, a card of %d bytes: %.300s", ask, len(card), card)
	}

	there := filepath.Join(t.TempDir(), "my ")
	os.Mkdir(there, 0o755)

	for text, want := range map[string]bool{
		"/home/you/my files/.ssh/config": false, "/home/you/my files (old)/.ssh/a b": false, there + "/.env": false, `C:\my files\.ssh\x`: false,
		"/opt/x/cat /home/you/.env": true, `~/bin/x --key="~/.ssh/id"`: true, "/x/y z /tmp/a": false,
	} {
		if isText(text) != want {
			t.Errorf("%q: taken for a text %v, want %v", text, !want, want)
		}
	}
}

// 3: what the card has no room for is counted.
func TestTheCardSaysHowManyMorePlacesThereAre(t *testing.T) {
	fresh(t)

	base := t.TempDir()
	os.Mkdir(filepath.Join(base, ".ssh"), 0o700)

	var links []string

	for n := range 8 {
		link := filepath.Join(base, fmt.Sprintf("l%d", n))
		if err := os.Symlink(filepath.Join(base, ".ssh"), link); err != nil {
			t.Skipf("links cannot be made here: %v", err)
		}

		links = append(links, link)
	}

	raw, _ := json.Marshal(map[string]any{"argv": links})
	held, _ := Met(raw)

	if card := held.Explain("Run", "en"); !strings.Contains(card, "And 2 more protected places.") {
		t.Errorf("the card is silent about two of them: %s", card)
	}

	if card := held.Explain("Изпълняване", "bg"); !strings.Contains(card, "И още защитени места: 2.") {
		t.Errorf("the card is silent about two of them: %s", card)
	}

	if _, once := held.Yes(held.Explain("Run", "en")); len(once) != 6 {
		t.Errorf("good for %v", once)
	}
}

// 4: a link above the protected place is not one into it. The yes is kept for
// the real place, and only for that.
func TestALinkAboveAProtectedPlaceIsAskedAboutOnce(t *testing.T) {
	root := fresh(t)
	base := t.TempDir()

	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real
	}

	for _, dir := range []string{"data/Work", "other/Work"} {
		os.MkdirAll(filepath.Join(base, dir), 0o755)
	}

	home, into := filepath.Join(base, "home"), filepath.Join(base, "into")
	if err := os.Symlink(filepath.Join(base, "data"), home); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	os.Symlink(filepath.Join(base, "data", "Work"), into)

	mine := Choices{Extra: []string{filepath.Join(base, "data", "Work"), filepath.Join(base, "other", "Work")}}
	Use(mine)

	place, keep := kept(filepath.Join(home, "Work", "x"))
	if want := filepath.Join(base, "data", "Work", "x"); !keep || place != want {
		t.Errorf("remembered %v as %q, want %q", keep, place, want)
	}

	if _, keep := kept(filepath.Join(into, "x")); keep {
		t.Error("a yes to a link into the place itself is remembered")
	}

	mine.Allowed = []string{place}
	Use(mine)

	if _, ask := Ask(filepath.Join(home, "Work", "x")); ask {
		t.Error("asked again")
	}

	os.Remove(home)
	os.Symlink(filepath.Join(base, "other"), home)

	if _, ask := Ask(filepath.Join(home, "Work", "x")); !ask {
		t.Error("the link leads elsewhere and it was not asked about")
	}

	// The brain's own folder, reached by a link above it.
	Use(Choices{})

	above := filepath.Join(base, "above")
	os.Symlink(filepath.Dir(root), above)

	if _, keep := kept(filepath.Join(above, filepath.Base(root), "permissions.json")); !keep {
		t.Error("a yes for a file of the brain by a link above it is not remembered")
	}
}

// 6: a short path with a blank in it is a path where its folder is there.
func TestAShortPathWithABlankIsNotCalledAText(t *testing.T) {
	fresh(t)

	project := t.TempDir()
	os.Mkdir(filepath.Join(project, "my proj"), 0o755)

	for path, text := range map[string]string{"my proj/.env": "", "cat proj/.env": "cat proj/.env"} {
		raw, _ := json.Marshal(map[string]string{"dir": project, "path": path})
		if held, ask := Met(raw); !ask || held.Path != filepath.Join(project, path) || held.Text != text {
			t.Errorf("%s: asked %v about %q and the text %q", path, ask, held.Path, held.Text)
		}
	}
}

// 7: where the reason is long, the first 200 characters hold the end of the
// place as well, in both languages.
func TestTheEndOfALongPlaceStandsBeforeALongReason(t *testing.T) {
	fresh(t)

	long := "/home/you/" + strings.Repeat("folder/", 60) + "the.file"

	for _, r := range BuiltIn {
		for _, lang := range []string{"en", "bg"} {
			card := ExplainIn("Create "+long, long, r, lang)

			reason := r.What + r.Why
			if lang == "bg" {
				reason = rulesBG[r.ID][0] + rulesBG[r.ID][1]
			}

			if len([]rune(reason)) > longReason && !strings.Contains(string([]rune(card)[:200]), "/the.file") {
				t.Errorf("%s in %s: the place comes too late: %.260s", r.ID, lang, card)
			}
		}

		if card := Explain("Create "+long, long, r); !asked(card, long, r) {
			t.Errorf("%s: a yes to its own card is good for nothing: %s", r.ID, card)
		}
	}
}

// 8: the place written to is asked about before what the text mentions, and one
// yes is for both.
func TestThePlaceComesBeforeTheText(t *testing.T) {
	fresh(t)

	place, text := filepath.Join(t.TempDir(), ".ssh", "a"), "first\nCOPY .env /app/.env\n"
	raw, _ := json.Marshal(map[string]string{"content": text, "path": place})

	held, ask := Met(raw)
	if !ask || held.Path != place {
		t.Fatalf("asked %v about %q", ask, held.Path)
	}

	card := held.Explain("Create", "en")
	if !strings.Contains(card, "Also: the text mentions .env.") {
		t.Errorf("the card is silent about the text: %s", card)
	}

	if bg := held.Explain("Създаване", "bg"); !strings.Contains(bg, "Също и: в текста се споменава .env.") {
		t.Errorf("the card is silent about the text: %s", bg)
	}

	if remember, _ := held.Yes(card); len(remember) != 2 || remember[0] != place || remember[1] != text {
		t.Errorf("remembered %q", remember)
	}
}
