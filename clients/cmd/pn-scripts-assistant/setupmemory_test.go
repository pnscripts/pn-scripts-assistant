package main

import (
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/modeldefaults"
	"pn-scripts-assistant/internal/preflight"
)

/*
 * Setup is told which model the brain it is opened for remembers with.
 *
 * It asks for that one by name. Told nothing, it asks for the model of a
 * new brain, and a brain from before 1.6, which remembers with the model of
 * then and has it installed, would be sent to setup at every start over a
 * download it does not need.
 */
func TestSetupIsToldWhichModelTheBrainRemembersWith(t *testing.T) {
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

	// A brain from before: a database and no word of when it was born.
	before := t.TempDir()
	if err := os.WriteFile(filepath.Join(before, "brain.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	setupRemembersWith(config.Path(before))

	if got := asksFor(); got != modeldefaults.EmbedderBefore16 {
		t.Errorf("for a brain from before 1.6 setup asks for %q; it remembers with %s", got, modeldefaults.EmbedderBefore16)
	}

	// A new brain: the model of the one table.
	setupRemembersWith(config.Path(t.TempDir()))

	if got := asksFor(); got != modeldefaults.DocumentEmbedder {
		t.Errorf("for a new brain setup asks for %q; the table says %s", got, modeldefaults.DocumentEmbedder)
	}

	// A brain whose settings name another one.
	named := t.TempDir()
	if err := os.WriteFile(config.Path(named), []byte("EMBEDDING_MODEL=mxbai-embed-large\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	setupRemembersWith(config.Path(named))

	if got := asksFor(); got != "mxbai-embed-large" {
		t.Errorf("for a brain whose settings name mxbai-embed-large setup asks for %q", got)
	}
}
