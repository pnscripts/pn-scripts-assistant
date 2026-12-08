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

	// A link to the service folder, under folders the write would make.
	os.MkdirAll(filepath.Join(home, ".config", "systemd", "user"), 0o755)
	os.Symlink(filepath.Join(home, ".config", "systemd"), filepath.Join(home, "l"))

	t.Setenv("HOME", home)

	// A link that points at a file not made yet: the write makes its target.
	os.MkdirAll(filepath.Join(home, ".local", "bin"), 0o755)
	dangling := filepath.Join(home, "notes", "later.sh")
	os.Symlink(filepath.Join(home, ".local", "bin", "ls"), dangling)

	self, _ := os.Executable()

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
		{WriteFile{}, filepath.Join(home, ".local", "bin", "ls"), false},
		{WriteFile{}, filepath.Join(home, "bin", "git"), false},
		{WriteFile{}, self, false},
		{WriteFile{}, filepath.Join(home, ".local", "share", "pn-scripts-assistant", "voices", "x.onnx"), false},
		{WriteFile{}, filepath.Join(home, ".local", "share", "pn-brain", "brain.conf"), false},
		{WriteFile{}, filepath.Join(home, ".local", "lib", "python3.12", "site-packages", "evil.pth"), false},
		{WriteFile{}, filepath.Join(home, "lib", "site-packages", "sitecustomize.py"), false},
		{WriteFile{}, filepath.Join(home, ".gitconfig"), false},
		{WriteFile{}, filepath.Join(home, "Desktop", "open.desktop"), false},
		{WriteFile{}, filepath.Join(home, "l", "new", "x.service"), false},
		{WriteFile{}, dangling, false},
		{RunCommand{}, filepath.Join(home, "notes", "new.md"), false},
	} {

		if got := PutBackFreely(c.tool, call(c.path), root); got != c.free {
			t.Errorf("%s %s: written freely %v, want %v", c.tool.Name(), c.path, got, c.free)
		}
	}

	if os.Geteuid() != 0 && PutBackFreely(WriteFile{}, call(unreadable), root) {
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
