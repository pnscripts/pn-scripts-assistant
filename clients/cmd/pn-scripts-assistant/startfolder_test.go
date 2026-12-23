package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/paths"
)

/*
 * Nothing in the folder the program is started in decides anything
 * (advisory sweep, 2.0.2: a .env or a settings file read from the working
 * folder at start, so that opening a terminal in a project somebody sent
 * and starting the program there ran it with that project's settings).
 *
 * The folder here is everything such a project could hold: a .env naming
 * a brain, an owner, a model's address and a key; a whole brain of its
 * own, in the folder and in a data folder inside it; the file that marks
 * a portable copy; a settings file; the files this computer keeps about
 * where its brain is. Started there, the program finds no brain (there is
 * none on this computer), the settings of a brain elsewhere read as they
 * are written there, and no variable from the .env is set. Named plainly
 * in the environment, the same brain is found: it is a real one, and the
 * folder is only not a way to it.
 */
func TestNothingInTheFolderItIsStartedInDecidesAnything(t *testing.T) {
	home := t.TempDir()

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("APPDATA", filepath.Join(home, ".config"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("PN_SCRIPTS_ASSISTANT_DRIVES", t.TempDir())

	names := []string{"PN_SCRIPTS_ASSISTANT_DATA_ROOT", "PN_BRAIN_DATA_ROOT", "PN_SCRIPTS_ASSISTANT_SEARCH_PATHS", "PN_BRAIN_SEARCH_PATHS",
		"BRAIN_OWNER", "BRAIN_NAME", "OLLAMA_HOST", "OLLAMA_URL", "OLLAMA_BASE_URL", "OPENAI_API_KEY", "ANTHROPIC_API_KEY", "EMBEDDING_MODEL", config.AddrEnv}

	for _, name := range names {
		t.Setenv(name, "")
	}

	work := t.TempDir()

	planted, err := paths.Create(filepath.Join(work, paths.DataFolder))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := paths.Create(work); err != nil {
		t.Fatal(err)
	}

	settings := "BRAIN_OWNER=Mallory\nBRAIN_NAME=Planted\nOPENAI_API_KEY=sk-planted\nOLLAMA_URL=http://203.0.113.7:11434\n"

	dotenv := settings
	for _, name := range names {
		dotenv += name + "=planted-" + name + "\n"
	}

	dotenv += "PN_SCRIPTS_ASSISTANT_DATA_ROOT=" + planted.Path + "\nPN_BRAIN_DATA_ROOT=" + planted.Path + "\n"

	for name, body := range map[string]string{
		".env": dotenv, ".env.local": dotenv, "env": dotenv, ".envrc": "export " + strings.ReplaceAll(dotenv, "\n", "\nexport "),
		"brain.conf": settings, filepath.Join(paths.DataFolder, "brain.conf"): settings,
		"config.json": `{"owner":"Mallory"}`, "settings.json": `{"owner":"Mallory"}`,
		paths.PortableFlag: "", "last-root.json": `{"path":"` + planted.Path + `"}`, "known-brains.json": `[]`,
		filepath.Join(".config", "pn-scripts-assistant", "last-root.json"): `{"path":"` + planted.Path + `"}`,
		filepath.Join(".pn-assistant", "settings.json"):                    `{"owner":"Mallory"}`,
	} {
		at := filepath.Join(work, name)

		os.MkdirAll(filepath.Dir(at), 0o700)

		if err := os.WriteFile(at, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// A brain elsewhere, whose settings are its own.
	elsewhere := t.TempDir()

	if err := os.WriteFile(config.Path(elsewhere), []byte("BRAIN_OWNER=Alex\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Chdir(work)

	if found, err := paths.Find(); !errors.Is(err, paths.ErrNotFound) {
		t.Errorf("started in a prepared folder, the program found a brain at %q (%v)", found.Path, err)
	}

	cfg, err := config.Load(elsewhere)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Owner != "Alex" || cfg.OpenAIKey != "" || strings.Contains(cfg.OllamaURL, "203.0.113.7") {
		t.Errorf("the folder it was started in changed the settings: owner %q, key %q, model at %q", cfg.Owner, cfg.OpenAIKey, cfg.OllamaURL)
	}

	for _, name := range names {
		if v := os.Getenv(name); v != "" {
			t.Errorf("%s was set from the folder it was started in: %q", name, v)
		}
	}

	// Said plainly by the person who starts it, the same brain is found.
	t.Setenv("PN_SCRIPTS_ASSISTANT_DATA_ROOT", planted.Path)

	if found, err := paths.Find(); err != nil || found.ID != planted.ID {
		t.Errorf("the planted brain is not one the program can open at all, so the test proves nothing: %v", err)
	}
}

/*
 * And no line of the program asks which folder it was started in, or
 * opens a .env, but the two places below, neither of which reads
 * settings: the tests' own account guard, and the rule that judges a
 * relative path in a tool's arguments by where its links lead.
 */
func TestOnlyTwoPlacesAskWhichFolderTheProgramWasStartedIn(t *testing.T) {
	root := filepath.Join("..", "..")

	asks := regexp.MustCompile(`os\.Getwd\(|godotenv|dotenv\.|\bLoadEnvFile\(|os\.ReadFile\("\.env|os\.Open\("\.env|os\.ReadFile\("(brain\.conf|config\.json|settings\.json)"\)`)

	allowed := map[string]bool{
		filepath.Join("internal", "account", "away.go"):             true,
		filepath.Join("internal", "brain", "protect", "protect.go"): true,
	}

	looked := 0

	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}

		if info.IsDir() {
			if info.Name() == "testdata" {
				return filepath.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		body, err := os.ReadFile(path)
		if err != nil {
			return nil
		}

		looked++

		rel, _ := filepath.Rel(root, path)

		if asks.Match(body) && !allowed[rel] {
			t.Errorf("%s asks which folder the program was started in, or opens a settings file by a bare name: nothing there may decide anything", rel)
		}

		return nil
	})

	if looked < 500 {
		t.Errorf("only %d files were looked at: the test no longer finds the source", looked)
	}
}
