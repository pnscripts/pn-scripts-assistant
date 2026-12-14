package brain

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/team"
)

/*
 * The model loaded ahead of a turn is the model that answers turns.
 *
 * A turn begins by asking Ollama to load the chat model while the question
 * is being embedded. It asked for the model the settings name. Where nobody
 * has chosen a model, the one that answers is the first of this machine's
 * order that is installed, which is often another: an install whose
 * settings named qwen2.5-coder:7b and which answered with llama3.2:3b had
 * the larger one loaded beside it at the start of every turn, several
 * gigabytes of memory and a share of the processor for a model that then
 * said nothing.
 */
func TestTheModelLoadedAheadOfATurnIsTheOneThatAnswers(t *testing.T) {
	var (
		mu     sync.Mutex
		warmed []string
	)

	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{
				{"name": "llama3.2:3b", "size": 2_000_000_000},
				{"name": "nomic-embed-text:latest", "size": 270_000_000},
			}})

		case "/api/ps":
			json.NewEncoder(w).Encode(map[string]any{"models": []any{}})

		case "/api/chat":
			var body struct {
				Model    string `json:"model"`
				Messages []any  `json:"messages"`
			}

			json.NewDecoder(r.Body).Decode(&body)

			if len(body.Messages) == 0 {
				mu.Lock()
				warmed = append(warmed, body.Model)
				mu.Unlock()
			}

			json.NewEncoder(w).Encode(map[string]any{
				"message": map[string]any{"role": "assistant", "content": ""}, "done": true,
			})

		default:
			http.Error(w, `{"error":"not here"}`, http.StatusNotFound)
		}
	}))
	defer ollama.Close()

	root := t.TempDir()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	cfg := config.Default()
	cfg.Owner = "Alex"
	cfg.OllamaURL = ollama.URL
	cfg.OllamaModel = "a-model-the-settings-name:7b" // named by the settings, chosen by nobody
	cfg.ModelChosen = false

	team.Forget()

	b := New(db, cfg, root, filepath.Join(root, "brain.sqlite"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(b.Stop)

	answers := b.modelRoles().Work
	if answers != "llama3.2:3b" {
		t.Fatalf("the model that answers is %q", answers)
	}

	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", &citing{reply: "Noted."})
	b.Agent.Model = nil

	if _, err := b.Chat(context.Background(), ChatRequest{Message: "Good morning, how are you today?", Provider: "ollama"}); err != nil {
		t.Fatal(err)
	}

	// The load is asked for in the background: it is waited for, briefly.
	deadline := time.Now().Add(5 * time.Second)

	for {
		mu.Lock()
		n := len(warmed)
		mu.Unlock()

		if n > 0 || time.Now().After(deadline) {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(warmed) == 0 {
		t.Fatal("no model was loaded ahead of the turn")
	}

	for _, model := range warmed {
		if model != answers {
			t.Errorf("%q was loaded ahead of the turn; turns are answered by %q", model, answers)
		}
	}
}
