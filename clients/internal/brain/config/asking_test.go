package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * Asking by default (1.6.0, ADR 0009).
 *
 * A new brain asks about what it has not been allowed („За новото“): every
 * action with consequences waits for its person, and the ones that cannot be
 * taken back (a message sent, an online calendar written, software installed
 * or removed, a command that deletes) are always asked. A brain upgraded from
 * an older version keeps what its person chose; one that only ever had the
 * old default („без питане“) is moved to asking, once, and says so.
 */
func TestANewBrainAsksAboutWhatItHasNotBeenAllowed(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")

	if got := Default().Freedom; got != "granted" {
		t.Errorf("a new brain starts at %q, want granted (asks about the new)", got)
	}

	root := t.TempDir()

	cfg, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if !cfg.New || cfg.Freedom != "granted" || cfg.AskingChanged {
		t.Fatalf("no settings file: new %v, freedom %q, notice %v", cfg.New, cfg.Freedom, cfg.AskingChanged)
	}

	// Written once, it reads back the same, with no notice: nothing changed.
	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	again, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if again.Freedom != "granted" || again.AskingChanged || again.FreedomChosen {
		t.Errorf("a new brain read back as %q, notice %v, chosen %v", again.Freedom, again.AskingChanged, again.FreedomChosen)
	}
}

func writeConf(t *testing.T, body string) (root, path string) {
	t.Helper()

	root = t.TempDir()
	path = filepath.Join(root, FileName)

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	return root, path
}

func TestAnUpgradedBrainOnTheOldDefaultIsMovedToAskingOnceWithANotice(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")

	for name, body := range map[string]string{
		"everything written": "# kept\nBRAIN_NAME=Ada\nBRAIN_FREEDOM=everything\n" + OpenedKey + "=1\nMAIL_PASSWORD=s3cret\n",
		"nothing written":    "# kept\nBRAIN_NAME=Ada\n" + OpenedKey + "=1\nMAIL_PASSWORD=s3cret\n",
		"before ADR 0007":    "# kept\nBRAIN_NAME=Ada\nBRAIN_FREEDOM=ask\nMAIL_PASSWORD=s3cret\n",
	} {
		root, path := writeConf(t, body)

		got, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}

		if got.Freedom != "granted" || !got.AskingChanged || got.FreedomChosen {
			t.Errorf("%s: freedom %q, notice %v, chosen %v; want granted, a notice, not chosen",
				name, got.Freedom, got.AskingChanged, got.FreedomChosen)
		}

		raw, _ := os.ReadFile(path)

		for _, kept := range []string{"# kept", "BRAIN_NAME=Ada", "MAIL_PASSWORD=s3cret",
			"BRAIN_FREEDOM=granted", FreedomChosenKey + "=0", AskingChangedKey + "=1"} {
			if !strings.Contains(string(raw), kept) {
				t.Errorf("%s: %q is missing after the upgrade:\n%s", name, kept, raw)
			}
		}

		if strings.Contains(string(raw), "BRAIN_FREEDOM=everything") {
			t.Errorf("%s: the old default is still written:\n%s", name, raw)
		}

		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("%s: the upgrade changed the file's permissions to %v", name, info.Mode().Perm())
		}

		// Once: its person goes back to acting freely, and that stays.
		got.Freedom, got.FreedomChosen, got.AskingChanged = "everything", true, false

		if err := got.Save(root); err != nil {
			t.Fatal(err)
		}

		for restart := 1; restart <= 2; restart++ {
			again, err := Load(root)
			if err != nil {
				t.Fatal(err)
			}

			if again.Freedom != "everything" || again.AskingChanged || !again.FreedomChosen {
				t.Errorf("%s, restart %d: a choice made after the upgrade came back as %q, notice %v",
					name, restart, again.Freedom, again.AskingChanged)
			}
		}
	}
}

// What its person chose is theirs: an older brain set to ask, or to do what
// was allowed, keeps it and is not told anything changed.
func TestAnUpgradedBrainKeepsWhatItsPersonChose(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")

	for _, freedom := range []string{"ask", "granted"} {
		root, path := writeConf(t, "BRAIN_NAME=Ada\nBRAIN_FREEDOM="+freedom+"\n"+OpenedKey+"=1\n")

		got, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}

		if got.Freedom != freedom || got.AskingChanged || !got.FreedomChosen {
			t.Errorf("%s: read as %q, notice %v, chosen %v", freedom, got.Freedom, got.AskingChanged, got.FreedomChosen)
		}

		raw, _ := os.ReadFile(path)
		if !strings.Contains(string(raw), "BRAIN_FREEDOM="+freedom) || !strings.Contains(string(raw), FreedomChosenKey+"=1") {
			t.Errorf("%s: the file should keep the choice and mark it chosen:\n%s", freedom, raw)
		}
	}

	// And "everything" chosen by its person in this version stays.
	root, _ := writeConf(t, "BRAIN_FREEDOM=everything\n"+OpenedKey+"=1\n"+FreedomChosenKey+"=1\n")

	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if got.Freedom != "everything" || got.AskingChanged {
		t.Errorf("a chosen everything read as %q, notice %v", got.Freedom, got.AskingChanged)
	}
}

// A value from the environment wins for the run and is never written down
// by the upgrade.
func TestTheAskingUpgradeDoesNotWriteTheEnvironmentDown(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "everything")

	root, path := writeConf(t, "BRAIN_FREEDOM=everything\n"+OpenedKey+"=1\n")

	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if got.Freedom != "everything" {
		t.Errorf("the environment did not win: %q", got.Freedom)
	}

	// The notice stays owed in the file and in what is saved: it is only
	// not said while the environment decides (Brain.AskingChanged).
	if !got.AskingChanged {
		t.Error("the notice was dropped because of the environment, and a save would lose it")
	}

	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "BRAIN_FREEDOM=granted") {
		t.Errorf("the file should say granted, whatever the environment says:\n%s", raw)
	}
}

// A file that cannot be written still reads as upgraded for this run.
func TestAReadOnlyFileStillAsks(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")

	if os.Getuid() == 0 {
		t.Skip("root writes a read-only file")
	}

	root, path := writeConf(t, "BRAIN_FREEDOM=everything\n"+OpenedKey+"=1\n")

	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { os.Chmod(root, 0o700) })

	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if got.Freedom != "granted" || !got.AskingChanged {
		t.Errorf("a read-only file read as %q, notice %v", got.Freedom, got.AskingChanged)
	}

	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "BRAIN_FREEDOM=everything") {
		t.Errorf("the read-only file was changed:\n%s", raw)
	}
}

// A word this program does not know already read as "ask", the careful one;
// moving it to "granted" would ask less. It is kept (review of ADR 0009).
func TestAnUnknownWordIsNotMovedToAskingLess(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")

	root, path := writeConf(t, "BRAIN_FREEDOM=sometimes\n"+OpenedKey+"=1\n")

	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if got.Freedom != "sometimes" || got.AskingChanged {
		t.Errorf("an unknown word read as %q, notice %v", got.Freedom, got.AskingChanged)
	}

	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "BRAIN_FREEDOM=sometimes") || !strings.Contains(string(raw), FreedomChosenKey+"=1") {
		t.Errorf("the file should keep the word and be marked:\n%s", raw)
	}
}
