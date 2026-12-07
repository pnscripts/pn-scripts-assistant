package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

/*
 * „Само за важното“ writes a file without asking only where a file is just
 * a file (review of ADR 0009): never the brain's own folder (its standing
 * yes answers, its protections), a shell profile, a program started at
 * login, a git hook or the system; never a file whose earlier version could
 * not be kept; and only the tools whose earlier version is kept at all.
 */
func TestOnlyAFileThatIsJustAFileIsWrittenFreely(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "brain")
	os.MkdirAll(root, 0o700)

	unreadable := filepath.Join(home, "locked.txt")
	os.WriteFile(unreadable, []byte("x"), 0o000)

	existing := filepath.Join(home, "notes", "old.md")
	os.MkdirAll(filepath.Dir(existing), 0o755)
	os.WriteFile(existing, []byte("old"), 0o644)

	link := filepath.Join(home, "notes", "link.json")
	os.Symlink(filepath.Join(root, "permissions.json"), link)

	call := func(path string) json.RawMessage {
		raw, _ := json.Marshal(map[string]string{"path": path, "content": "x"})
		return raw
	}

	for _, c := range []struct {
		tool Tool
		path string
		free bool
	}{
		{WriteFile{}, filepath.Join(home, "notes", "new.md"), true},
		{WriteFile{}, existing, true},
		{WriteFile{}, "notes/relative.md", false},
		{WriteFile{}, filepath.Join(root, "permissions.json"), false},
		{WriteFile{}, filepath.Join(root, "protected.json"), false},
		{WriteFile{}, filepath.Join(root, "brain.conf"), false},
		{WriteFile{}, link, false},
		{WriteFile{}, filepath.Join(home, ".bashrc"), false},
		{WriteFile{}, filepath.Join(home, ".profile"), false},
		{WriteFile{}, filepath.Join(home, ".config", "autostart", "x.desktop"), false},
		{WriteFile{}, filepath.Join(home, ".config", "systemd", "user", "x.service"), false},
		{WriteFile{}, filepath.Join(home, ".config", "pn-scripts-assistant", "last-root.json"), false},
		{WriteFile{}, filepath.Join(home, "project", ".git", "hooks", "pre-commit"), false},
		{WriteFile{}, "/etc/hosts", false},
		{RunCommand{}, filepath.Join(home, "notes", "new.md"), false},
	} {
		if os.Getuid() == 0 && c.path == unreadable {
			continue
		}

		if got := PutBackFreely(c.tool, call(c.path), root); got != c.free {
			t.Errorf("%s %s: written freely %v, want %v", c.tool.Name(), c.path, got, c.free)
		}
	}

	if os.Getuid() != 0 && PutBackFreely(WriteFile{}, call(unreadable), root) {
		t.Error("a file whose earlier version cannot be read is written without asking")
	}

	big := filepath.Join(home, "big.bin")
	f, _ := os.Create(big)
	f.Truncate(KeptAtMost + 1)
	f.Close()

	if PutBackFreely(WriteFile{}, call(big), root) {
		t.Error("a file too big to keep a copy of is written without asking")
	}
}
