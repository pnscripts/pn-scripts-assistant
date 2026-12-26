package preflight

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// standInOllama is an ollama command that runs this script and nothing else.
func standInOllama(t *testing.T, script string) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ollama"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir)

	return dir
}

// Another computer that is switched off is asked once: the command, which
// waits for as long as it likes, is not sent after it before the window opens.
func TestASilentComputerElsewhereIsNotAskedTwice(t *testing.T) {
	dir := standInOllama(t, `echo asked >> "$0.asked"; echo NAME; echo "bge-m3:latest x"`)
	t.Cleanup(func() { ollamaAsked.Store(nil) })
	AskOllamaAt("http://ollama.invalid:11434")

	if got := installedModels(); len(got) > 0 {
		t.Errorf("it has %v", got)
	}

	if _, err := os.Stat(filepath.Join(dir, "ollama.asked")); err == nil {
		t.Error("the command was sent to the computer that does not answer")
	}
}

// A command here that never answers does not hold the start either.
func TestTheCommandIsNotWaitedForWithoutEnd(t *testing.T) {
	standInOllama(t, "exec /bin/sleep 60")
	t.Setenv("OLLAMA_BASE_URL", "http://127.0.0.1:9")

	began := time.Now()
	installedModels()

	if took := time.Since(began); took > 30*time.Second {
		t.Errorf("it waited %s", took)
	}
}

// An OLLAMA_HOST its person set stands while the settings name no address.
func TestAnOllamaHostOfItsPersonStands(t *testing.T) {
	t.Setenv("OLLAMA_HOST", "127.0.0.1:9999")
	t.Setenv("OLLAMA_BASE_URL", "")
	t.Cleanup(func() { ollamaAsked.Store(nil) })
	ollamaAsked.Store(nil)

	if env := OllamaCommand(t.Context(), "list").Env; env != nil {
		t.Errorf("it is asked with %s", env[len(env)-1])
	}
}

// Without the command here, a model is taken away over the address.
func TestAModelIsRemovedOverTheAddress(t *testing.T) {
	var asked []string

	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
	}))
	defer ollama.Close()

	t.Setenv("OLLAMA_BASE_URL", ollama.URL)
	t.Setenv("PATH", t.TempDir())

	if err := RemoveModel("bge-m3"); err != nil || !slices.Contains(asked, "DELETE /api/delete") {
		t.Errorf("asked %v, %v", asked, err)
	}
}

// The room is asked where the models go: with the system's own Ollama that is
// its folder, and with none here the person's.
func TestTheSystemsOllamaKeepsItsOwnModels(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the system's Ollama is Linux's")
	}

	t.Setenv("OLLAMA_MODELS", "")
	t.Setenv("OLLAMA_BASE_URL", "http://127.0.0.1:9")

	was := systemStore
	t.Cleanup(func() { systemStore = was })
	systemStore = filepath.Join(t.TempDir(), "ollama", ".ollama", "models")

	if err := os.MkdirAll(filepath.Dir(filepath.Dir(systemStore)), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", t.TempDir())

	if got := modelStore(); got != ModelDir() {
		t.Errorf("with no Ollama here: %s", got)
	}

	standInOllama(t, "exit 0")

	if got := modelStore(); got != systemStore {
		t.Errorf("with the system's: %s", got)
	}
}

// What came of any model that was not finished is found, a file that no model
// names yet too, and one of a whole model is not;
// and nothing of an Ollama that is on another computer.
func TestTheUnfinishedPartsAreFound(t *testing.T) {
	store := t.TempDir()
	t.Setenv("OLLAMA_MODELS", store)
	t.Setenv("OLLAMA_BASE_URL", "http://127.0.0.1:9")

	blobs := filepath.Join(store, "blobs")
	if err := os.MkdirAll(blobs, 0o755); err != nil {
		t.Fatal(err)
	}

	whole, nobodys := strings.Repeat("a", 64), strings.Repeat("b", 64)
	named := filepath.Join(store, "manifests", "registry.ollama.ai", "library", "m", "latest")

	if err := os.MkdirAll(filepath.Dir(named), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(named, []byte(`{"layers":[{"digest":"sha256:`+whole+`"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, f := range []string{"sha256-a-partial", "sha256-a-partial-0", "sha256-" + whole, "sha256-" + nobodys} {
		if err := os.WriteFile(filepath.Join(blobs, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if got := UnfinishedFiles(); len(got) != 3 || got[filepath.Join(blobs, "sha256-"+whole)] {
		t.Errorf("unfinished: %v", got)
	}

	t.Setenv("OLLAMA_BASE_URL", "http://ollama.invalid:11434")

	if got := UnfinishedFiles(); len(got) != 0 {
		t.Errorf("elsewhere: %v", got)
	}
}
