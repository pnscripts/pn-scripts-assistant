package main

import (
	"os"
	"path/filepath"
	"testing"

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

	sayWhichBrainThisIs()

	if got := asksFor(); got != "nomic-embed-text" {
		t.Errorf("for a brain from before 1.6 the doctor asks for %q; it remembers with nomic-embed-text", got)
	}

	// No brain on this computer yet: the model of a new one.
	preflight.RememberWith("")
	t.Setenv("PN_SCRIPTS_ASSISTANT_DATA_ROOT", filepath.Join(t.TempDir(), "nothing-here"))

	sayWhichBrainThisIs()

	if got := asksFor(); got != "bge-m3" {
		t.Errorf("with no brain yet the doctor asks for %q", got)
	}
}
