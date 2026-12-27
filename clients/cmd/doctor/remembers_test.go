package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/preflight"
)

/*
 * The doctor asks for the memory model of the brain on this computer.
 *
 * Since 1.6 the requirement names one model: the one the brain remembers
 * with. The doctor never said which brain it is, so on an install from
 * before 1.6, which remembers with nomic-embed-text and has it, it reported
 * the memory model missing, ended with an error, and with --install --yes
 * downloaded 1.2 GB nobody needed.
 */
func TestTheDoctorAsksForTheModelThisBrainRemembersWith(t *testing.T) {
	for _, name := range []string{"EMBEDDING_MODEL", "OLLAMA_DEFAULT_MODEL"} {
		if value, set := os.LookupEnv(name); set {
			os.Unsetenv(name)
			t.Cleanup(func() { os.Setenv(name, value) })
		}
	}

	t.Cleanup(func() { preflight.RememberWith("") })

	asksFor := func() string {
		for _, r := range preflight.Requirements() {
			if r.Name == "Embedding model" {
				if cmd := r.InstallCmd(); len(cmd) == 3 {
					return cmd[2]
				}
			}
		}

		return ""
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))

	// A brain from before 1.6: its folder, its database, no word of when
	// it was born and no line naming a model.
	before := t.TempDir()

	for name, content := range map[string]string{".brain-root.json": `{"id":"doctor-test","schema":1}`, "brain.sqlite": ""} {
		if err := os.WriteFile(filepath.Join(before, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PN_SCRIPTS_ASSISTANT_DATA_ROOT", before)

	// With a settings file of then, which the doctor only reads: it used
	// to be loaded the way the program loads it, which writes this
	// release's one-time marks into a file from before.
	settings := "BRAIN_NAME=Ada\nBRAIN_FREEDOM=everything\n"

	if err := os.WriteFile(filepath.Join(before, "brain.conf"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}

	sayWhichBrainThisIs()

	if got := asksFor(); got != "nomic-embed-text" {
		t.Errorf("for a brain from before 1.6 the doctor asks for %q; it remembers with nomic-embed-text", got)
	}

	if now, err := os.ReadFile(filepath.Join(before, "brain.conf")); err != nil || string(now) != settings {
		t.Errorf("the doctor changed the settings file it was only to read:\n%s", now)
	}

	if found, _ := os.ReadDir(before); len(found) != 3 {
		t.Errorf("the doctor left %d things in the brain's folder, there were 3", len(found))
	}

	// No brain on this computer yet: the model of a new one.
	preflight.RememberWith("")
	t.Setenv("PN_SCRIPTS_ASSISTANT_DATA_ROOT", filepath.Join(t.TempDir(), "nothing-here"))

	sayWhichBrainThisIs()

	if got := asksFor(); got != "bge-m3" {
		t.Errorf("with no brain yet the doctor asks for %q", got)
	}
}

/*
 * With the brain's drive away the doctor does not ask for a memory model
 * it cannot know.
 *
 * Nothing says which model the memory on that drive was made by. Asked
 * for the model of a new brain, an older install was told its memory model
 * was missing, and --install --yes downloaded 1.2 GB it would never use.
 * Any model for memory that is installed is counted, and the doctor says
 * that the brain is not connected.
 */
func TestWithTheBrainAwayTheDoctorCountsAnyMemoryModel(t *testing.T) {
	t.Cleanup(func() { preflight.RememberWith("") })

	nothingFound := func() (paths.Root, error) { return paths.Root{}, paths.ErrNotFound }
	away := func() (string, bool) { return "/media/somebody/DRIVE/pn-scripts-assistant", true }

	said := sayWhichBrain(nothingFound, away)

	if !strings.Contains(said, "/media/somebody/DRIVE/pn-scripts-assistant") {
		t.Errorf("the doctor does not say the brain is away: %q", said)
	}

	if !preflight.AnyMemoryModelCounts() {
		t.Error("with the brain away the doctor still asks for one memory model by name")
	}

	// No brain was ever here: the model of a new one, and nothing to say.
	preflight.RememberWith("")

	if said := sayWhichBrain(nothingFound, func() (string, bool) { return "", false }); said != "" {
		t.Errorf("with no brain anywhere the doctor says %q", said)
	}

	if preflight.AnyMemoryModelCounts() {
		t.Error("with no brain anywhere any memory model counts")
	}
}

// Asked at the address the brain's settings name: with an Ollama on another
// computer the doctor found it missing here and offered to install one.
func TestTheDoctorAsksTheOllamaTheSettingsName(t *testing.T) {
	t.Setenv("OLLAMA_BASE_URL", "")
	t.Cleanup(func() { preflight.RememberWith(""); preflight.AskOllamaAt("") })

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "brain.conf"), []byte("OLLAMA_BASE_URL=http://ollama.invalid:11434\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	sayWhichBrain(func() (paths.Root, error) { return paths.Root{Path: root}, nil }, nil)

	if got := preflight.OllamaURL(); got != "http://ollama.invalid:11434" {
		t.Errorf("it asks %s", got)
	}
}
