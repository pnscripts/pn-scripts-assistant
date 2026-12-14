package brain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/modeldefaults"
)

// anOllamaOfBefore lists the models an install from before 1.6 has and
// writes down every model it is asked to download.
type anOllamaOfBefore struct {
	mu      sync.Mutex
	fetched []string
	server  *httptest.Server
}

func newOllamaOfBefore(t *testing.T, has ...string) *anOllamaOfBefore {
	t.Helper()

	o := &anOllamaOfBefore{}

	o.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			list := []map[string]any{}
			for _, name := range has {
				list = append(list, map[string]any{"name": name, "size": 1})
			}

			json.NewEncoder(w).Encode(map[string]any{"models": list})

		case "/api/pull":
			var body struct {
				Name string `json:"name"`
			}

			_ = json.NewDecoder(r.Body).Decode(&body)

			o.mu.Lock()
			o.fetched = append(o.fetched, body.Name)
			o.mu.Unlock()

			w.Write([]byte(`{"status":"success"}` + "\n"))

		default:
			http.NotFound(w, r)
		}
	}))

	t.Cleanup(o.server.Close)

	return o
}

func (o *anOllamaOfBefore) downloads() []string {
	o.mu.Lock()
	defer o.mu.Unlock()

	return append([]string{}, o.fetched...)
}

/*
 * An upgrade to 1.6 changes no model and downloads nothing by itself.
 *
 * 1.6 has newer defaults (docs/decisions/0012). An install from before
 * names its models in its settings, or names none and has run on the
 * defaults of then: either way it starts 1.6 with the same two models,
 * and the start, which makes sure the models are there and fetches a
 * missing one, finds nothing missing. Walked the way the program starts:
 * the settings are read from the brain's folder, the brain is opened on
 * its store, and the same call main makes is made against an Ollama that
 * has exactly what such an install has.
 */
func TestAnUpgradeKeepsItsModelsAndFetchesNothing(t *testing.T) {
	for _, name := range []string{"OLLAMA_DEFAULT_MODEL", "EMBEDDING_MODEL", "OLLAMA_BASE_URL"} {
		if value, set := os.LookupEnv(name); set {
			os.Unsetenv(name)
			t.Cleanup(func() { os.Setenv(name, value) })
		}
	}

	for _, c := range []struct {
		what, file, chat, embed string
		has                     []string
	}{
		{
			what:  "an install that never named a model",
			file:  "BRAIN_NAME=Ada\n",
			chat:  config.ChatModelBefore16,
			embed: config.EmbedModelBefore16,
			has:   []string{"qwen2.5-coder:7b", "llama3.2:3b", "nomic-embed-text:latest"},
		},
		{
			what:  "an install with no settings file at all",
			chat:  config.ChatModelBefore16,
			embed: config.EmbedModelBefore16,
			has:   []string{"qwen2.5-coder:7b", "nomic-embed-text:latest"},
		},
		{
			what:  "an install whose settings name its models",
			file:  "OLLAMA_DEFAULT_MODEL=llama3.2:3b\nEMBEDDING_MODEL=nomic-embed-text\n",
			chat:  "llama3.2:3b",
			embed: "nomic-embed-text",
			has:   []string{"llama3.2:3b", "nomic-embed-text:latest"},
		},
	} {
		t.Run(c.what, func(t *testing.T) {
			root := t.TempDir()

			// A brain of before: its store, with a memory in it, and no
			// word of when it was born.
			db, err := store.Open(filepath.Join(root, "brain.sqlite"))
			if err != nil {
				t.Fatal(err)
			}

			if _, err := db.AddFact("note", "the office is on Lipa street", []float32{1, 0.5, 0.25}); err != nil {
				t.Fatal(err)
			}

			db.Close()

			if c.file != "" {
				if err := os.WriteFile(filepath.Join(root, config.FileName), []byte(c.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			ollama := newOllamaOfBefore(t, c.has...)

			cfg, err := config.Load(root)
			if err != nil {
				t.Fatal(err)
			}

			cfg.OllamaURL = ollama.server.URL

			if cfg.OllamaModel != c.chat || cfg.EmbedModel != c.embed {
				t.Fatalf("after the upgrade the settings name %q and %q; before they were %q and %q",
					cfg.OllamaModel, cfg.EmbedModel, c.chat, c.embed)
			}

			b := brainWith(t, root, cfg)

			if got := b.ollama.EmbedName; got != c.embed {
				t.Errorf("memory is asked of %q; it was made by %q", got, c.embed)
			}

			chosen, err := models.EnsureAllowed(context.Background(), models.New(cfg.OllamaURL),
				cfg.OllamaModel, b.Settings().EmbedModel, nil, nil)
			if err != nil {
				t.Fatal(err)
			}

			if chosen != c.chat {
				t.Errorf("it answers with %q after the upgrade; before it was %q", chosen, c.chat)
			}

			if got := ollama.downloads(); len(got) != 0 {
				t.Errorf("the upgrade downloaded %v by itself", got)
			}
		})
	}

	// And the check is not blind: a new brain on that same Ollama does ask
	// for the models of the table, which that install does not have.
	root := t.TempDir()

	ollama := newOllamaOfBefore(t, "some-other-model:1b")

	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}

	cfg.OllamaURL = ollama.server.URL

	b := brainWith(t, root, cfg)

	if _, err := models.EnsureAllowed(context.Background(), models.New(cfg.OllamaURL),
		cfg.OllamaModel, b.Settings().EmbedModel, nil, nil); err != nil {
		t.Fatal(err)
	}

	want := modeldefaults.Unknown()

	got := ollama.downloads()
	if len(got) != 2 || got[0] != want.Embedder || got[1] != want.Chat {
		t.Errorf("a new brain fetched %v; the table says %s and %s", got, want.Embedder, want.Chat)
	}
}
