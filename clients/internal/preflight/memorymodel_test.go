package preflight

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"pn-scripts-assistant/internal/modeldefaults"
)

// anOllamaWith is a stand-in Ollama that lists these models, and nothing
// else of an Ollama is on this machine for the test.
func anOllamaWith(t *testing.T, names ...string) {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)

			return
		}

		list := []map[string]string{}
		for _, name := range names {
			list = append(list, map[string]string{"name": name})
		}

		json.NewEncoder(w).Encode(map[string]any{"models": list})
	}))

	t.Cleanup(server.Close)

	t.Setenv("OLLAMA_BASE_URL", server.URL)
	t.Setenv("PATH", t.TempDir())
}

func stateOf(t *testing.T, name string) (State, string) {
	t.Helper()

	for _, result := range Check() {
		if result.Requirement.Name == name {
			return result.State, result.Detail
		}
	}

	t.Fatalf("there is no requirement called %q", name)

	return Unknown, ""
}

/*
 * The model that remembers is not a model to talk to.
 *
 * Setup told a chat model from an embedding model by the word "embed" in
 * its name. The default for memory is bge-m3 since 1.6, which has no such
 * word: a machine with only that one installed was told it had a chat
 * model, and setup finished on a program that could not answer.
 */
func TestTheMemoryModelIsNotCountedAsAChatModel(t *testing.T) {
	anOllamaWith(t, "bge-m3:latest", "nomic-embed-text:latest", "mxbai-embed-large:latest")

	if got := aChatModelHere(); got != "" {
		t.Errorf("%q was taken for a model that can hold a conversation", got)
	}

	if state, detail := stateOf(t, "Chat model"); state != Missing {
		t.Errorf("the chat model reads as %s (%s) with only embedding models installed", state.Label(), detail)
	}

	for _, name := range []string{"bge-m3", "bge-m3:latest", "BGE-M3:567m", "nomic-embed-text", "all-minilm:l6-v2", "qwen3-embedding:0.6b", "multilingual-e5-large"} {
		if !modeldefaults.Embeds(name) {
			t.Errorf("%s is not known as an embedding model", name)
		}
	}

	for _, name := range []string{"qwen3:8b", "qwen3:4b", "llama3.2:3b", "qwen2.5-coder:7b", "gemma3:4b", "deepseek-r1:8b", "mistral:7b"} {
		if modeldefaults.Embeds(name) {
			t.Errorf("%s is taken for an embedding model", name)
		}
	}
}

/*
 * A brain that was set up before 1.6 is not sent back to setup.
 *
 * Its memory model is the one of then. The requirement is that the
 * assistant can remember, and any embedding model lets it: asked for the
 * new default by name, the program would open setup at the next start over
 * a download nobody needs. What setup installs where there is none is the
 * default of the one table.
 */
func TestAnyEmbeddingModelLetsItRemember(t *testing.T) {
	anOllamaWith(t, "qwen2.5-coder:7b", "nomic-embed-text:latest")

	if state, detail := stateOf(t, "Embedding model"); state != OK || detail != "nomic-embed-text:latest" {
		t.Errorf("with the memory model of before 1.6: %s (%s)", state.Label(), detail)
	}

	if blocking := Blocking(Check()); len(blocking) > 0 {
		for _, b := range blocking {
			if b.Requirement.Name == "Embedding model" || b.Requirement.Name == "Chat model" {
				t.Errorf("a brain set up before 1.6 is told %s is missing", b.Requirement.Name)
			}
		}
	}

	want, size := RecommendMemoryModel(DetectHardware())

	anOllamaWith(t, "qwen2.5-coder:7b", "nomic-embed-text:latest", want+":latest")

	if state, detail := stateOf(t, "Embedding model"); state != OK || detail != want+":latest" {
		t.Errorf("with the default installed as well it names %q (%s)", detail, state.Label())
	}

	anOllamaWith(t, "qwen2.5-coder:7b")

	if state, _ := stateOf(t, "Embedding model"); state != Missing {
		t.Errorf("with no embedding model it reads as %s", state.Label())
	}

	for _, r := range Requirements() {
		if r.Name != "Embedding model" {
			continue
		}

		if cmd := r.InstallCmd(); len(cmd) != 3 || cmd[0] != "ollama" || cmd[1] != "pull" || cmd[2] != want {
			t.Errorf("setup installs %v for memory; the table says %s", cmd, want)
		}

		if r.Size == "" || "~"+r.Size != size && r.Size != size {
			t.Errorf("the download is said to be %q; the table says %q", r.Size, size)
		}
	}
}
