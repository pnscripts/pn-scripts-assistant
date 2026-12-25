package protect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The reason stands where a phone's notice shows it, whatever is long.
func TestTheReasonIsSeenInTheFirstTwoHundredCharacters(t *testing.T) {
	fresh(t)

	long := "/home/you/" + strings.Repeat("folder/", 60) + ".ssh/config"

	for _, card := range []string{
		Explain("Create "+long, long, BuiltIn[0]),
		Explain("Create notes.md (84043 bytes)", strings.Repeat("a line\n", 9000)+"see ~/.ssh/config", BuiltIn[0]),
		Explain("Read /home/you/.ssh/config", "/home/you/.ssh/config", BuiltIn[0]),
	} {
		if start := string([]rune(card)[:min(200, len([]rune(card)))]); !strings.Contains(start, "Private keys for every machine you log into") {
			t.Errorf("the reason comes too late: %.260s", card)
		}
	}

	bg := ExplainIn("Създаване на "+long, long, BuiltIn[0], "bg")
	if !strings.HasPrefix(bg, "SSH ключове. Частни ключове") {
		t.Errorf("the reason comes too late in Bulgarian: %.260s", bg)
	}
}

// What is a path stays one on the card, blanks and all.
func TestAPathWithBlanksIsNotTakenForAText(t *testing.T) {
	fresh(t)

	dir := filepath.Join(t.TempDir(), "my keys")
	os.MkdirAll(dir, 0o755)

	there := filepath.Join(dir, "id.pem")
	os.WriteFile(there, nil, 0o600)

	for text, want := range map[string]bool{
		there: false, "/home/you/my files/.ssh/config": false, `C:\my files\x.pem`: false, "~/my files/x.pem": false, ".env": false,
		"COPY .env /app/.env": true, "cat /home/me/.env": true, "/x/.ssh/a\nand more": true, "/home/you/.ssh/config\n": false,
	} {
		if isText(text) != want {
			t.Errorf("%q: taken for a text %v, want %v", text, !want, want)
		}
	}
}

/*
 * A call that names two protected places behind links gets one card with both:
 * neither yes is remembered, so asked about one by one they would never both
 * be allowed.
 */
func TestTwoLinksInOneCallAreOnOneCard(t *testing.T) {
	fresh(t)

	base := t.TempDir()
	keys, a, b := filepath.Join(base, ".ssh"), filepath.Join(base, "a"), filepath.Join(base, "b")
	plain := filepath.Join(base, ".env")
	os.Mkdir(keys, 0o700)

	if os.Symlink(keys, a) != nil || os.Symlink(keys, b) != nil {
		t.Skip("links cannot be made here")
	}

	raw, _ := json.Marshal(map[string]string{"from": a, "out": b, "with": plain, "words": "see ~/.ssh/config now"})

	held, ask := Met(raw)
	if !ask {
		t.Fatal("not asked about")
	}

	card := held.Explain("Copy", "en")
	for _, want := range []string{a, b, plain, "the text mentions ~/.ssh/config"} {
		if !strings.Contains(card, want) {
			t.Errorf("the card does not name %s: %s", want, card)
		}
	}

	remember, once := held.Yes(card)
	if strings.Join(once, "|") != a+"|"+b || strings.Join(remember, "|") != plain+"|see ~/.ssh/config now" {
		t.Errorf("remembered %v, once %v", remember, once)
	}

	if _, once := held.Yes("Copy " + a); len(once) != 0 {
		t.Errorf("good for %v, which the card did not name", once)
	}

	// Without a link it is one at a time, as before.
	raw, _ = json.Marshal(map[string]string{"from": filepath.Join(keys, "x"), "out": plain})
	if held, _ := Met(raw); len(held.Also) != 0 {
		t.Errorf("also on the card: %v", held.Also)
	}
}
