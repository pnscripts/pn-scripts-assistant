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
 * The model asked for is the one this brain remembers with.
 *
 * A brain set up before 1.6 remembers with the model of then: asked for
 * the new default by name it would be sent back to setup at the next start
 * over a download it does not need. A new brain remembers with the model
 * of the one table: told that the older model already on the computer will
 * do, setup downloaded nothing, and the first start then fetched 1.2 GB by
 * itself, or, where it may not, remembered nothing.
 */
func TestTheMemoryModelAskedForIsTheOneThisBrainRemembersWith(t *testing.T) {
	t.Cleanup(func() { RememberWith("") })

	table, size := RecommendMemoryModel(DetectHardware())

	installs := func() string {
		for _, r := range Requirements() {
			if r.Name == "Embedding model" {
				if cmd := r.InstallCmd(); len(cmd) == 3 && cmd[0] == "ollama" && cmd[1] == "pull" {
					return cmd[2]
				}
			}
		}

		return ""
	}

	// A new brain: nothing has named a model, so it is the table's.
	RememberWith("")
	anOllamaWith(t, "qwen2.5-coder:7b", "nomic-embed-text:latest")

	if state, detail := stateOf(t, "Embedding model"); state != Missing {
		t.Errorf("a new brain with only the model of before 1.6 installed: %s (%s); it remembers with %s", state.Label(), detail, table)
	}

	if got := installs(); got != table {
		t.Errorf("setup installs %q for a new brain's memory; the table says %s", got, table)
	}

	anOllamaWith(t, "qwen2.5-coder:7b", "nomic-embed-text:latest", table+":latest")

	if state, detail := stateOf(t, "Embedding model"); state != OK || detail != table+":latest" {
		t.Errorf("with the table's model installed: %s (%s)", state.Label(), detail)
	}

	for _, r := range Requirements() {
		if r.Name == "Embedding model" && r.Size != size {
			t.Errorf("the download is said to be %q; the table says %q", r.Size, size)
		}
	}

	// A brain from before: its settings name the model of then.
	RememberWith(modeldefaults.EmbedderBefore16)
	anOllamaWith(t, "qwen2.5-coder:7b", "nomic-embed-text:latest")

	if state, detail := stateOf(t, "Embedding model"); state != OK || detail != "nomic-embed-text:latest" {
		t.Errorf("a brain set up before 1.6, its own model installed: %s (%s)", state.Label(), detail)
	}

	for _, b := range Blocking(Check()) {
		if b.Requirement.Name == "Embedding model" || b.Requirement.Name == "Chat model" {
			t.Errorf("a brain set up before 1.6 is told %s is missing", b.Requirement.Name)
		}
	}

	if got := installs(); got != modeldefaults.EmbedderBefore16 {
		t.Errorf("for a brain that remembers with %s setup would install %q", modeldefaults.EmbedderBefore16, got)
	}

	// Its own model gone, and the new one there for documents: not the same.
	anOllamaWith(t, "qwen2.5-coder:7b", table+":latest")

	if state, detail := stateOf(t, "Embedding model"); state != Missing {
		t.Errorf("a brain that remembers with %s, only %s installed: %s (%s)", modeldefaults.EmbedderBefore16, table, state.Label(), detail)
	}

	anOllamaWith(t, "qwen2.5-coder:7b")

	if state, _ := stateOf(t, "Embedding model"); state != Missing {
		t.Errorf("with no embedding model it reads as %s", state.Label())
	}
}

/*
 * Where the brain cannot be read (its drive is away), any model for
 * memory that is installed counts, and only with none is one asked for.
 */
func TestWithTheBrainAwayAnyInstalledMemoryModelCounts(t *testing.T) {
	t.Cleanup(func() { RememberWith("") })

	table, _ := RecommendMemoryModel(DetectHardware())

	RememberWithAny()

	anOllamaWith(t, "qwen2.5-coder:7b", "nomic-embed-text:latest")

	if state, detail := stateOf(t, "Embedding model"); state != OK || detail != "nomic-embed-text:latest" {
		t.Errorf("the brain away, the older memory model installed: %s (%s)", state.Label(), detail)
	}

	anOllamaWith(t, "qwen2.5-coder:7b", "nomic-embed-text:latest", table+":latest")

	if state, detail := stateOf(t, "Embedding model"); state != OK || detail != table+":latest" {
		t.Errorf("both installed, it names %q (%s)", detail, state.Label())
	}

	anOllamaWith(t, "qwen2.5-coder:7b")

	if state, _ := stateOf(t, "Embedding model"); state != Missing {
		t.Errorf("with no model for memory at all it reads as %s", state.Label())
	}

	// Told a name again, it asks for that one.
	RememberWith(modeldefaults.EmbedderBefore16)

	anOllamaWith(t, "qwen2.5-coder:7b", table+":latest")

	if state, _ := stateOf(t, "Embedding model"); state != Missing {
		t.Errorf("told the brain remembers with %s, and only %s installed: %s", modeldefaults.EmbedderBefore16, table, state.Label())
	}
}
