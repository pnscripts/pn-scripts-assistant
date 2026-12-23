package protect

import (
	"os"
	"path/filepath"
	"testing"
)

/*
 * A link is asked about by where it leads, whichever rule that place is
 * under and whether or not anything is there yet (advisory sweep, 2.0.2).
 *
 * The case: a project somebody cloned, or an archive somebody unpacked,
 * carries "docs/notes.txt", which is a link to the SSH key, to a .env, or
 * to a file the brain has not made yet in its own folder. The name says
 * nothing. Reading through it reads the key; writing through a link whose
 * target is not there yet makes the target, with words the model chose.
 */
func TestALinkIsAskedAboutByWhereItLeads(t *testing.T) {
	root := fresh(t)

	home := t.TempDir()
	project := filepath.Join(home, "project")

	for _, dir := range []string{
		filepath.Join(home, ".ssh"),
		filepath.Join(home, "elsewhere"),
		filepath.Join(project, "docs"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(home, "elsewhere", ".env"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(home, "elsewhere", "plain.txt"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(home, "elsewhere", "server.pem"), []byte("x"), 0o600)

	link := func(name, to string) string {
		t.Helper()

		at := filepath.Join(project, "docs", name)

		if err := os.Symlink(to, at); err != nil {
			t.Skipf("links cannot be made here: %v", err)
		}

		return at
	}

	for what, path := range map[string]string{
		"a link to a file in the SSH folder":             link("a.txt", filepath.Join(home, ".ssh", "config")),
		"a link to a .env":                               link("b.txt", filepath.Join(home, "elsewhere", ".env")),
		"a link to a certificate":                        link("c.txt", filepath.Join(home, "elsewhere", "server.pem")),
		"a relative link to a file in the SSH folder":    link("d.txt", filepath.Join("..", "..", ".ssh", "config")),
		"a link to the SSH folder, and a file in it":     filepath.Join(link("e", filepath.Join(home, ".ssh")), "config"),
		"a link to a key not made yet":                   link("f.txt", filepath.Join(home, ".ssh", "authorized_keys")),
		"a relative link to a key not made yet":          link("g.txt", filepath.Join("..", "..", ".ssh", "authorized_keys")),
		"a link to a .env not made yet":                  link("h.txt", filepath.Join(home, "elsewhere", ".env.production")),
		"a link to a brain file not made yet":            link("i.txt", filepath.Join(root, "permissions.json")),
		"a link to a link to a key not made yet":         link("j.txt", link("j-inner.txt", filepath.Join(home, ".ssh", "id_new"))),
		"a link to a missing folder in the brain folder": filepath.Join(link("k", filepath.Join(root, "new")), "x.json"),
		"a new file under a link to the SSH folder":      filepath.Join(link("l", filepath.Join(home, ".ssh")), "new", "x.txt"),
	} {
		if _, ask := Ask(path); !ask {
			t.Errorf("%s was not asked about (%s)", what, path)
		}

		if !IsSensitive(path) {
			t.Errorf("%s is not held as protected (%s)", what, path)
		}

		if held, _, ask := InArguments([]byte(`{"path": ` + quoted(path) + `}`)); !ask || held != path {
			t.Errorf("%s in a call's arguments was not asked about (%s)", what, path)
		}
	}

	// And what is only a link is not a secret: to a plain file, to a plain
	// file not made yet, and one that goes round in a circle.
	os.Symlink(filepath.Join(project, "docs", "round-b"), filepath.Join(project, "docs", "round-a"))
	os.Symlink(filepath.Join(project, "docs", "round-a"), filepath.Join(project, "docs", "round-b"))

	for what, path := range map[string]string{
		"a link to a plain file":              link("m.txt", filepath.Join(home, "elsewhere", "plain.txt")),
		"a link to a plain file not made yet": link("n.txt", filepath.Join(home, "elsewhere", "later.txt")),
		"a link that goes round in a circle":  filepath.Join(project, "docs", "round-a"),
		"a plain file":                        filepath.Join(home, "elsewhere", "plain.txt"),
	} {
		if rule, ask := Ask(path); ask {
			t.Errorf("%s was asked about as %q (%s)", what, rule.ID, path)
		}
	}
}

func quoted(s string) string {
	out := []byte{'"'}

	for _, c := range []byte(s) {
		if c == '\\' || c == '"' {
			out = append(out, '\\')
		}

		out = append(out, c)
	}

	return string(append(out, '"'))
}
