package preflight

import (
	"testing"

	"pn-scripts-assistant/internal/account"
)

// Ollama started from a copy from the Microsoft Store looks for its own files
// by the name it was started by, so that name has to be the real one.
func TestTheStoresCopyPutsOllamaWhereItIsReallyKept(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())

	ordinary := ownOllamaFolder()

	t.Cleanup(account.PretendPackaged(true))

	cache, err := account.CacheDir()
	if err != nil {
		t.Fatal(err)
	}

	if packaged := ownOllamaFolder(); packaged == ordinary || len(packaged) <= len(cache) || packaged[:len(cache)] != cache {
		t.Errorf("Ollama goes into %s, and the package's own folder is %s", packaged, cache)
	}
}
