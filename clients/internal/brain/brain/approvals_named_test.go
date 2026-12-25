package brain

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/tools"
)

// answers puts a write to its person with the card given, says yes, and is
// whether the file was written.
func answers(t *testing.T, b *Brain, path, content, card string) bool {
	t.Helper()

	args, _ := json.Marshal(map[string]string{"path": path, "content": content})

	id, err := b.DB.RecordInvocationIn(0, "write_file", string(args), card, "", string(tools.Mutating))
	if err != nil {
		t.Fatal(err)
	}

	b.Decide(context.Background(), id, true)

	raw, _ := os.ReadFile(path)

	return string(raw) == content
}

func cardOf(t *testing.T, path, content string) (string, bool) {
	t.Helper()

	args, _ := json.Marshal(map[string]string{"path": path, "content": content})
	held, ask := protect.Met(args)

	return held.Explain("Create", "en"), ask
}

/*
 * Finding 1 of review pass 11 and B of pass 12: a yes is good only for the
 * place its card named and, when a link leads there, only for that once.
 */
func TestAYesToALinkIsForThatOnceAndForThePlaceTheCardNamed(t *testing.T) {
	b := testBrain(t)
	t.Cleanup(func() { protect.Use(protect.Choices{}) })

	home := t.TempDir()
	out := filepath.Join(home, "game", "out")
	path := filepath.Join(out, "config")

	for _, dir := range []string{"game", ".ssh", ".gnupg"} {
		os.MkdirAll(filepath.Join(home, dir), 0o755)
	}

	point := func(to string) {
		t.Helper()
		os.Remove(out)

		if err := os.Symlink(filepath.Join(home, to), out); err != nil {
			t.Skipf("links cannot be made here: %v", err)
		}
	}

	point(".ssh")

	if answers(t, b, path, "bare", "Create "+path) {
		t.Fatal("a yes to a card that did not say where the link leads was enough")
	}

	card, ask := cardOf(t, path, "one")
	if !ask {
		t.Fatal("not asked about")
	}

	point(".gnupg")

	if answers(t, b, path, "elsewhere", card) {
		t.Fatal("the yes was good for another place than the one on the card")
	}

	point(".ssh")

	if !answers(t, b, path, "one", card) {
		t.Fatal("the yes was not enough for the call it was given to")
	}

	if _, ask := cardOf(t, path, "two"); !ask || len(protect.InForce().Allowed) != 0 {
		t.Errorf("the yes was remembered: %v", protect.InForce().Allowed)
	}

	// Every call is asked about, and every yes carries its call out.
	if !answers(t, b, path, "two", card) {
		t.Error("the second yes did nothing")
	}

	// What 2.0.3 remembered for the name of the link opens nothing.
	protect.Use(protect.Choices{Allowed: []string{out, path}})

	if _, ask := cardOf(t, path, "three"); !ask {
		t.Error("a yes kept for the name of a link answered for the SSH folder")
	}
}

// A home folder that is a link itself is not such a link: the yes to a key in
// it is remembered, for the real place, until the link leads elsewhere.
func TestAYesInAHomeFolderBehindALinkIsRemembered(t *testing.T) {
	b := testBrain(t)
	t.Cleanup(func() { protect.Use(protect.Choices{}) })

	base := t.TempDir()
	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real
	}

	for _, dir := range []string{"data/me/.ssh", "data/other/.ssh"} {
		os.MkdirAll(filepath.Join(base, dir), 0o700)
	}

	home := filepath.Join(base, "home")
	path := filepath.Join(home, ".ssh", "config")

	if err := os.Symlink(filepath.Join(base, "data", "me"), home); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	card, ask := cardOf(t, path, "one")
	if !ask || !answers(t, b, path, "one", card) {
		t.Fatalf("asked %v, or the yes was not enough", ask)
	}

	if _, ask := cardOf(t, path, "two"); ask {
		t.Errorf("asked again: %v", protect.InForce().Allowed)
	}

	if want := filepath.Join(base, "data", "me", ".ssh", "config"); !protect.WasAllowed(want) {
		t.Errorf("what is remembered is not the real place: %v", protect.InForce().Allowed)
	}

	os.Remove(home)
	os.Symlink(filepath.Join(base, "data", "other"), home)

	if _, ask := cardOf(t, path, "three"); !ask {
		t.Error("the link leads to another home folder and it was not asked about")
	}
}

// A yes to a text that mentions a protected place is remembered for that very
// text, as in 2.0.3, and the write goes on.
func TestAYesToATextThatMentionsAProtectedPlaceIsNotAskedAgain(t *testing.T) {
	b := testBrain(t)
	t.Cleanup(func() { protect.Use(protect.Choices{}) })

	for _, content := range []string{strings.Repeat("a line\n", 9000) + "see ~/.ssh/config\n", "COPY .env /app/.env"} {
		path := filepath.Join(t.TempDir(), "notes.md")

		card, ask := cardOf(t, path, content)
		if !ask || !answers(t, b, path, content, card) {
			t.Fatalf("asked %v, or the yes was not enough: %s", ask, card)
		}

		if again, ask := cardOf(t, path, content); ask {
			t.Errorf("asked again: %s", again)
		}

		if _, ask := cardOf(t, path, content+" and ~/.aws/credentials"); !ask {
			t.Error("another text went without a question")
		}
	}
}

/*
 * D and E of review pass 12: a yes that does not hold says why. The question
 * may be from before an update and name no place, or the link was pointed
 * elsewhere between the question and the yes.
 */
func TestAYesThatDoesNotHoldSaysWhy(t *testing.T) {
	b := testBrain(t)
	t.Cleanup(func() { protect.Use(protect.Choices{}) })

	home := t.TempDir()
	for _, dir := range []string{".ssh", ".gnupg", "game"} {
		os.MkdirAll(filepath.Join(home, dir), 0o755)
	}

	yes := func(path, card string) string {
		t.Helper()

		args, _ := json.Marshal(map[string]string{"path": path, "content": "x"})

		id, err := b.DB.RecordInvocationIn(0, "write_file", string(args), card, "", string(tools.Mutating))
		if err != nil {
			t.Fatal(err)
		}

		_, err = b.Decide(context.Background(), id, true)
		if _, there := os.Stat(path); err == nil || there == nil {
			t.Fatalf("it was written: %v", err)
		}

		return err.Error()
	}

	key := filepath.Join(home, ".ssh", "config")
	if said := yes(key, "Create "+key+" (1 byte)"); !strings.Contains(said, "did not name it") || !strings.Contains(said, "new question") || strings.Contains(said, "not asked about first") {
		t.Errorf("after an update: %s", said)
	}

	out := filepath.Join(home, "game", "out")
	if err := os.Symlink(filepath.Join(home, ".ssh"), out); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	through := filepath.Join(out, "new")
	card, _ := cardOf(t, through, "x")

	os.Remove(out)
	os.Symlink(filepath.Join(home, ".gnupg"), out)

	if said := yes(through, card); !strings.Contains(said, "leads to another place now") {
		t.Errorf("after the link was changed: %s", said)
	}
}
