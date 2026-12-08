package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// How fast it speaks is remembered, and a file that never said is as before.
func TestTheVoicesPaceIsRemembered(t *testing.T) {
	root := t.TempDir()

	cfg := Default()

	if cfg.VoicePace != 0 {
		t.Fatalf("a fresh brain has a pace of %v", cfg.VoicePace)
	}

	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(filepath.Join(root, FileName))
	if strings.Contains(string(raw), "BRAIN_VOICE_PACE") {
		t.Error("a pace nobody set is written into the settings")
	}

	cfg.VoicePace = 1.2

	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	back, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if back.VoicePace != 1.2 {
		t.Errorf("came back as %v", back.VoicePace)
	}
}
