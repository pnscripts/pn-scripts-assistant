package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/server"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/terms"
	"pn-scripts-assistant/internal/brain/vault"
	"pn-scripts-assistant/internal/setup"
)

// aNewBrain is what a first start has when setup ends: the brain it made in
// the account's own folder, open and held, with setup's answers in it.
func aNewBrain(t *testing.T) (string, *store.DB, paths.Root, *server.Lock) {
	t.Helper()

	home := moveHome(t)
	t.Setenv(vault.KeyringEnv, "file")
	t.Cleanup(func() { vault.Use(nil) })

	db, root, err := openDB()
	if err != nil {
		t.Fatal(err)
	}

	lock, err := server.Claim(root.Path)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := terms.Accept(root.Path, terms.Version, "en", time.Now()); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(root.Path)
	if err != nil {
		t.Fatal(err)
	}

	cfg.Name, cfg.ModelLater = "Vera", true

	if err := cfg.Save(root.Path); err != nil {
		t.Fatal(err)
	}

	if _, err := db.NewConversation("Said before"); err != nil {
		t.Fatal(err)
	}

	return home, db, root, lock
}

// theNextStart is where the program would open the brain next, and what is
// written there.
func theNextStart(t *testing.T) (paths.Root, config.Config) {
	t.Helper()

	next, err := paths.Find()
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(next.Path)
	if err != nil {
		t.Fatal(err)
	}

	return next, cfg
}

/*
 * The folder chosen under Details in setup was accepted and not used
 * (27.12.2026): the assistant went on in the first one. Now it is the brain:
 * with the terms, the settings and what the database holds, open and held
 * there, found there by the next start, and nothing left behind.
 */
func TestTheFolderChosenInSetupIsTheOneUsed(t *testing.T) {
	home, db, root, lock := aNewBrain(t)
	chosen := filepath.Join(home, "Documents", "Mine")

	db, now, lock, err := openWhereChosen(db, root, lock, chosen)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	defer lock.Release()

	if now.Path != chosen || now.ID != root.ID {
		t.Fatalf("it goes on with %s (%s), chosen was %s (%s)", now.Path, now.ID, chosen, root.ID)
	}

	if said, err := db.LatestConversation(); err != nil || said == nil || said.Title != "Said before" {
		t.Errorf("the database did not come along: %+v (%v)", said, err)
	}

	if !assistantRuns(chosen) {
		t.Error("the brain is not held where it is now")
	}

	next, cfg := theNextStart(t)

	if next.Path != chosen {
		t.Errorf("the next start opens %s", next.Path)
	}

	if cfg.Name != "Vera" || !cfg.ModelLater || !terms.Accepted(chosen) {
		t.Errorf("setup's answers did not come along: %q, later %v, terms %v", cfg.Name, cfg.ModelLater, terms.Accepted(chosen))
	}

	if _, err := os.Stat(root.Path); !os.IsNotExist(err) {
		t.Errorf("the first folder is still there: %v", err)
	}
}

// Nothing chosen, or the folder it is in already: nothing is closed or moved.
func TestABrainThatStaysIsNotTouched(t *testing.T) {
	home, db, root, lock := aNewBrain(t)
	defer db.Close()
	defer lock.Release()

	link := filepath.Join(home, "link")
	if err := os.Symlink(root.Path, link); err != nil {
		t.Skip("no links here: ", err)
	}

	for _, chosen := range []string{"", root.Path, root.Path + string(filepath.Separator), link} {
		same, now, held, err := openWhereChosen(db, root, lock, chosen)
		if err != nil || same != db || now != root || held != lock {
			t.Errorf("chosen %q: %v %v", chosen, now, err)
		}
	}
}

// A folder that cannot be used leaves the brain where it was, open and held,
// and leaves nothing in the folder that would be taken for a brain.
func TestAFolderThatCannotBeUsedLeavesTheBrainWhereItWas(t *testing.T) {
	home, db, root, lock := aNewBrain(t)

	// Somebody's own file with the name of one of the brain's.
	taken := filepath.Join(home, "Taken")
	if err := os.MkdirAll(taken, 0o755); err != nil {
		t.Fatal(err)
	}

	mine := filepath.Join(taken, filepath.Base(config.Path(root.Path)))
	if err := os.WriteFile(mine, []byte("my own notes"), 0o600); err != nil {
		t.Fatal(err)
	}

	// A temporary folder: the next start would not open a brain there.
	temporary := filepath.Join(home, "temporary")
	finder.TemporaryBases = func() []string { return []string{temporary} }

	for _, chosen := range []string{taken, filepath.Join(root.Path, "inside"), filepath.Join(temporary, "Brain")} {
		var err error

		var now paths.Root

		if db, now, lock, err = openWhereChosen(db, root, lock, chosen); err != nil {
			t.Fatal(err)
		}

		if now.Path != root.Path || !assistantRuns(root.Path) {
			t.Errorf("chosen %s: it goes on with %s", chosen, now.Path)
		}

		if _, err := os.Stat(filepath.Join(chosen, paths.Marker)); err == nil {
			t.Errorf("%s is marked as a brain", chosen)
		}

		if next, cfg := theNextStart(t); next.Path != root.Path || cfg.Name != "Vera" {
			t.Errorf("chosen %s: the next start opens %s of %q", chosen, next.Path, cfg.Name)
		}
	}

	if raw, _ := os.ReadFile(mine); string(raw) != "my own notes" {
		t.Errorf("a file of its person was written over: %q", raw)
	}

	db.Close()
	lock.Release()
}

// A folder with a brain in it: that brain is opened as it is, and the first
// one is neither mixed into it nor removed.
func TestAChosenFolderWithABrainIsOpenedAsItIs(t *testing.T) {
	home, db, root, lock := aNewBrain(t)
	chosen := filepath.Join(home, "Earlier")

	there, err := paths.Create(chosen)
	if err != nil {
		t.Fatal(err)
	}

	db, now, lock, err := openWhereChosen(db, root, lock, chosen)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	defer lock.Release()

	if now.Path != chosen || now.ID != there.ID {
		t.Errorf("it opened %+v", now)
	}

	if said, err := db.LatestConversation(); err != nil || said != nil {
		t.Errorf("the two were mixed: %+v (%v)", said, err)
	}

	if _, err := os.Stat(root.DatabasePath()); err != nil {
		t.Errorf("the first brain is gone: %v", err)
	}
}

// And while another copy has that brain open, it is left alone.
func TestAChosenFolderInUseIsLeftAlone(t *testing.T) {
	home, db, root, lock := aNewBrain(t)
	defer db.Close()

	chosen := filepath.Join(home, "Earlier")
	if _, err := paths.Create(chosen); err != nil {
		t.Fatal(err)
	}

	other, err := server.Claim(chosen)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()

	if moved, err := keepWhereChosen(root, chosen, lock.Release); moved || !errors.Is(err, setup.ErrRunsThere) {
		t.Errorf("moved %v, %v", moved, err)
	}

	lock.Release()
}

// The setup command moves it before it starts the assistant.
func TestTheSetupCommandMovesItToo(t *testing.T) {
	home, db, root, lock := aNewBrain(t)
	db.Close()
	lock.Release()

	chosen := filepath.Join(home, "Mine")
	moveWhereChosen(root, chosen)

	if next, cfg := theNextStart(t); next.Path != chosen || cfg.Name != "Vera" {
		t.Errorf("the next start opens %s of %q", next.Path, cfg.Name)
	}

	if assistantRuns(chosen) {
		t.Error("the setup command still holds it")
	}
}

// Both ways setup is opened end so, and only when it was seen through. Their
// window cannot open in a test, so their text is held.
func TestSetupsFolderIsUsedByBothWaysIn(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{
		"runApp":           `(?s)notAccepted\(finished, root\.Path\).*?if finished \{\s+if db, root, lock, err = openWhereChosen\(db, root, lock, chosen\).*?config\.Load\(root\.Path\).*?setupIsDone\(root\.Path\)`,
		"runSetup":         `(?s)if !finished \{\s+return nil.*?if !beside \{.*?setupIsDone\(root\.Path\).*?moveWhereChosen\(root, chosen\).*?brain\.Start\(\)`,
		"runFirstRunSetup": `(?s)r\.Borrowed \{\s+srv\.StaysHere\(\)`,
	} {
		body := regexp.MustCompile(`(?s)\nfunc ` + name + `\(.*?\n}\n`).FindString(string(src))
		if !regexp.MustCompile(want).MatchString(body) {
			t.Errorf("%s does not", name)
		}

		if strings.Contains(body, "paths.Choose(") {
			t.Errorf("%s makes an empty brain in the chosen folder", name)
		}
	}
}
