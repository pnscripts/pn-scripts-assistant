package config

import "testing"

// "Pause" on the Documents screen holds the reading of documents over a
// restart, and a fresh brain reads.
func TestPausedReadingIsRemembered(t *testing.T) {
	root := t.TempDir()

	cfg := Default()
	if cfg.PauseReading {
		t.Fatal("a fresh brain does not read its documents")
	}

	cfg.PauseReading = true

	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	back, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if !back.PauseReading {
		t.Fatal("the pause was forgotten")
	}

	back.PauseReading = false
	_ = back.Save(root)

	if again, _ := Load(root); again.PauseReading {
		t.Fatal("the pause could not be lifted")
	}
}
