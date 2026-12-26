package vault

import (
	"path/filepath"
	"testing"
)

// The copy from the Microsoft Store and the ordinary one keep their keys
// apart. A brain made with one opens with the other, and goes on opening once
// the first is gone.
func TestAKeyOfTheOtherWindowsCopyOpensTheBrain(t *testing.T) {
	dir := t.TempDir()
	ordinary := dpapi{dir: filepath.Join(dir, "ordinary")}
	store := dpapi{dir: filepath.Join(dir, "store"), other: ordinary.dir}

	if _, err := store.Get("ab12"); err != ErrNotFound {
		t.Fatalf("a key nobody has: %v", err)
	}

	if err := ordinary.Set("ab12", []byte("secret")); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if got, err := store.Get("ab12"); err != nil || string(got) != "secret" {
			t.Fatalf("the other copy's key: %q %v", got, err)
		}

		// The second time without the first copy.
		if err := ordinary.Delete("ab12"); err != nil {
			t.Fatal(err)
		}
	}
}
