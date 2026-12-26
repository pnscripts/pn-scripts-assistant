package preflight

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	_ "pn-scripts-assistant/internal/account"
)

// Removing Godot takes the engine and its templates, and not what was saved
// while playing the games made with it, which Godot keeps beside them.
func TestRemovingGodotLeavesSavedGames(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	saved := filepath.Join(home, ".local", "share", "godot", "app_userdata", "My game", "save.dat")
	engine := filepath.Join(GodotFolder("4.7.2"), "godot")
	template := filepath.Join(home, ".local", "share", "godot", "export_templates", "4.7.2.stable", "linux")

	for _, path := range []string{saved, engine, template} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := removeGodot(io.Discard); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(saved); err != nil {
		t.Errorf("the saved game is gone: %v", err)
	}

	for _, path := range []string{engine, template} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s is still there", path)
		}
	}
}

// A Godot of somebody's own, which the installer leaves alone, stays too, and
// so do its sources and the templates of another release.
func TestRemovingGodotLeavesSomebodysOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	own := []string{
		filepath.Join(home, ".local", "bin", "godot4"),
		filepath.Join(home, ".local", "src", "godot", "SConstruct"),
		filepath.Join(home, ".local", "share", "godot", "export_templates", "4.3.stable", "linux"),
	}

	for _, path := range own {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := removeGodot(io.Discard); err != nil {
		t.Fatal(err)
	}

	for _, path := range own {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("gone: %v", err)
		}
	}
}
