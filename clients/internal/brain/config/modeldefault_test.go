package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/modeldefaults"
)

/*
 * Newer default models (1.6.0, docs/decisions/0012).
 *
 * A new brain is given the models of package modeldefaults. A brain that
 * was here before keeps the models it has: the ones its settings file
 * names, and where the file names none (it never had to), the ones every
 * release before 1.6 read in their place. An upgrade changes no model, so
 * it starts no download and never asks a question with a model the
 * memory was not made by.
 */

func noModelInTheEnvironment(t *testing.T) {
	t.Helper()

	for _, key := range []string{"OLLAMA_DEFAULT_MODEL", "EMBEDDING_MODEL", "OLLAMA_MODEL_CHOSEN"} {
		t.Setenv(key, "")
	}
}

func TestANewBrainIsGivenTheDefaultsOfTheOneTable(t *testing.T) {
	noModelInTheEnvironment(t)

	want := modeldefaults.Unknown()

	d := Default()
	if d.OllamaModel != want.Chat || d.EmbedModel != want.Embedder {
		t.Errorf("the settings start with %q and %q; the table says %q and %q",
			d.OllamaModel, d.EmbedModel, want.Chat, want.Embedder)
	}

	root := t.TempDir()

	cfg, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.OllamaModel != want.Chat || cfg.EmbedModel != want.Embedder {
		t.Errorf("a new brain reads %q and %q", cfg.OllamaModel, cfg.EmbedModel)
	}

	// A new brain whose file names no model (written by hand, or by a
	// step that sets one line) is still a new brain.
	if err := os.WriteFile(filepath.Join(root, FileName), []byte("BRAIN_NAME=Ada\n"+PrivateByDefaultKey+"=1\nBRAIN_OPENED=1\nBRAIN_FREEDOM_CHOSEN=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := WriteBornAnew(root); err != nil {
		t.Fatal(err)
	}

	cfg, err = Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.OllamaModel != want.Chat || cfg.EmbedModel != want.Embedder {
		t.Errorf("a new brain with a short file reads %q and %q", cfg.OllamaModel, cfg.EmbedModel)
	}
}

func TestAnUpgradeChangesNoModel(t *testing.T) {
	noModelInTheEnvironment(t)

	// A brain from before has a database and no word of when it was born.
	before := func(t *testing.T, file string) string {
		t.Helper()

		root := t.TempDir()

		if err := os.WriteFile(filepath.Join(root, databaseName), []byte("a database"), 0o600); err != nil {
			t.Fatal(err)
		}

		if file != "" {
			if err := os.WriteFile(filepath.Join(root, FileName), []byte(file), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		return root
	}

	for _, tc := range []struct {
		name, file, chat, embed string
	}{
		{"the file names both", "OLLAMA_DEFAULT_MODEL=llama3.2:3b\nEMBEDDING_MODEL=mxbai-embed-large\n", "llama3.2:3b", "mxbai-embed-large"},
		{"the file names the old defaults", "OLLAMA_DEFAULT_MODEL=qwen2.5-coder:7b\nEMBEDDING_MODEL=nomic-embed-text\n", "qwen2.5-coder:7b", "nomic-embed-text"},
		{"the file names neither", "BRAIN_NAME=Ada\n", ChatModelBefore16, EmbedModelBefore16},
		{"the file names only the chat model", "OLLAMA_DEFAULT_MODEL=mistral:7b\n", "mistral:7b", EmbedModelBefore16},
		{"the file names only the memory model", "EMBEDDING_MODEL=bge-m3\n", ChatModelBefore16, "bge-m3"},
		{"there is no file", "", ChatModelBefore16, EmbedModelBefore16},
	} {
		root := before(t, tc.file)

		cfg, err := Load(root)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		if cfg.OllamaModel != tc.chat || cfg.EmbedModel != tc.embed {
			t.Errorf("%s: read %q and %q, want %q and %q", tc.name, cfg.OllamaModel, cfg.EmbedModel, tc.chat, tc.embed)
		}

		// Saved and read again, and read a third time: the same.
		if err := cfg.Save(root); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		again, err := Load(root)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		if again.OllamaModel != tc.chat || again.EmbedModel != tc.embed {
			t.Errorf("%s: after a save it reads %q and %q", tc.name, again.OllamaModel, again.EmbedModel)
		}
	}

	if ChatModelBefore16 != "qwen2.5-coder:7b" || EmbedModelBefore16 != "nomic-embed-text" {
		t.Errorf("the defaults of before 1.6 were qwen2.5-coder:7b and nomic-embed-text, not %q and %q",
			ChatModelBefore16, EmbedModelBefore16)
	}
}

// The environment still names a model for one run, on any brain.
func TestTheEnvironmentStillNamesAModel(t *testing.T) {
	noModelInTheEnvironment(t)
	t.Setenv("EMBEDDING_MODEL", "from-the-environment")

	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if cfg.EmbedModel != "from-the-environment" {
		t.Errorf("read %q", cfg.EmbedModel)
	}
}

/*
 * The memory model a brain's settings name can be read without changing
 * the settings.
 *
 * Load is not a read: on a file from before 1.6 it writes the one-time
 * marks of this release. A command that only looks (the doctor) has to
 * learn which model a brain remembers with and leave the file as it found
 * it, and must be told the same name Load would give.
 */
func TestTheMemoryModelIsReadWithoutChangingTheSettings(t *testing.T) {
	noModelInTheEnvironment(t)

	for _, tc := range []struct {
		name, file string
		before     bool
		want       string
	}{
		{"a brain from before 1.6 that names no model", "BRAIN_NAME=Ada\n", true, EmbedModelBefore16},
		{"a brain from before 1.6 with no settings file", "", true, EmbedModelBefore16},
		{"a brain from before 1.6 that names one", "BRAIN_NAME=Ada\nEMBEDDING_MODEL=mxbai-embed-large\n", true, "mxbai-embed-large"},
		{"a new brain", "", false, Default().EmbedModel},
		{"a new brain that names one", "EMBEDDING_MODEL=mxbai-embed-large\n", false, "mxbai-embed-large"},
	} {
		root := t.TempDir()

		if tc.before {
			if err := os.WriteFile(filepath.Join(root, databaseName), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}

		if tc.file != "" {
			if err := os.WriteFile(Path(root), []byte(tc.file), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		entries := func() []string {
			found, err := os.ReadDir(root)
			if err != nil {
				t.Fatal(err)
			}

			var names []string
			for _, e := range found {
				names = append(names, e.Name())
			}

			return names
		}

		before := entries()

		got, err := MemoryModelNamed(root)
		if err != nil || got != tc.want {
			t.Errorf("%s: read %q, want %q: %v", tc.name, got, tc.want, err)
		}

		if after := entries(); strings.Join(after, " ") != strings.Join(before, " ") {
			t.Errorf("%s: the folder held %v and now holds %v", tc.name, before, after)
		}

		if tc.file != "" {
			if now, err := os.ReadFile(Path(root)); err != nil || string(now) != tc.file {
				t.Errorf("%s: the settings file was changed:\n%s", tc.name, now)
			}
		}

		// And it is the name the program itself reads.
		cfg, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}

		if cfg.EmbedModel != got {
			t.Errorf("%s: read %q without changing anything, and the program reads %q", tc.name, got, cfg.EmbedModel)
		}
	}

	t.Setenv("EMBEDDING_MODEL", "from-the-environment")

	if got, _ := MemoryModelNamed(t.TempDir()); got != "from-the-environment" {
		t.Errorf("with the environment naming one it read %q", got)
	}
}
