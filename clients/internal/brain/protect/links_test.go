package protect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

/*
 * ".." after a link is counted from where the link leads, as the system
 * counts it, not from the name the link has (review of 2.0.2, pass 1).
 *
 * "project/d/../x" with d a link to a folder inside the brain is not
 * "project/x": the system goes into the brain's folder first and up from
 * there. The path was cleaned as text before its links were read, so the
 * write landed in the brain's folder with no question.
 */
func TestTwoDotsAfterALinkAreCountedFromWhereItLeads(t *testing.T) {
	root := fresh(t)

	home := t.TempDir()
	project := filepath.Join(home, "project")

	for _, dir := range []string{
		filepath.Join(root, "knowledge", "deep"),
		filepath.Join(home, ".ssh", "keys"),
		project,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	os.WriteFile(filepath.Join(root, "protected.json"), []byte("{}"), 0o600)

	link := func(name, to string) string {
		t.Helper()

		at := filepath.Join(project, name)

		if err := os.Symlink(to, at); err != nil {
			t.Skipf("links cannot be made here: %v", err)
		}

		return at
	}

	d := link("d", filepath.Join(root, "knowledge"))
	deep := link("deep", filepath.Join(root, "knowledge", "deep"))
	keys := link("k", filepath.Join(home, ".ssh", "keys"))

	// Written by hand, never through filepath.Join, which would clean
	// the two dots away before the test begins.
	sep := string(filepath.Separator)

	for what, path := range map[string]string{
		"up from a link into the brain's folder, a file that is there": d + sep + ".." + sep + "protected.json",
		"the same, a file not made yet":                                d + sep + ".." + sep + "new.json",
		"up twice from a link two folders down":                        deep + sep + ".." + sep + ".." + sep + "new.json",
		"up from a link into the SSH folder":                           keys + sep + ".." + sep + "authorized_keys",
		"a dangling link whose own target goes up from a link":         link("n.txt", "d"+sep+".."+sep+"later.json"),
		"through a folder that is not there, and up again":             d + sep + ".." + sep + "nowhere" + sep + ".." + sep + "new.json",
	} {
		if _, ask := Ask(path); !ask {
			t.Errorf("%s was not asked about (%s)", what, path)
		}

		if !IsSensitive(path) {
			t.Errorf("%s is not held as protected (%s)", what, path)
		}
	}

	// And two dots that lead nowhere protected are still nobody's business.
	os.MkdirAll(filepath.Join(home, "elsewhere", "sub"), 0o755)

	plain := link("p", filepath.Join(home, "elsewhere", "sub"))

	for what, path := range map[string]string{
		"up from a link to a plain folder": plain + sep + ".." + sep + "notes.txt",
		"up inside the project, no link":   project + sep + "src" + sep + ".." + sep + "notes.txt",
	} {
		if rule, ask := Ask(path); ask {
			t.Errorf("%s was asked about as %q (%s)", what, rule.ID, path)
		}
	}
}

/*
 * A long text that happens to begin with a slash is not walked as a path
 * (review of 2.0.2, pass 1). Every string of every call is asked about, a
 * file's whole content included, and the walk up a path was made once for
 * each slash in it: a source file of 275 000 characters that began with a
 * comment took a minute.
 */
func TestALongTextThatBeginsWithASlashIsNotWalkedAsAPath(t *testing.T) {
	fresh(t)

	for what, text := range map[string]string{
		"a source file that begins with a comment": "/* a comment */\n" + strings.Repeat("int a = b / c; // half\n", 15000),
		"nothing but slashes":                      strings.Repeat("/", 300000),
		"a very deep path of short names":          strings.Repeat("/a", 150000),
	} {
		began := time.Now()

		Ask(text)
		IsSensitive(text)

		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("%s (%d characters) took %s to be asked about", what, len(text), took.Round(time.Millisecond))
		}
	}

	// A path as long as a system opens is still followed.
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o755)

	long := filepath.Join(home, "l")
	if err := os.Symlink(filepath.Join(home, ".ssh"), long); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	path := long + strings.Repeat(string(filepath.Separator)+".", 1500) + string(filepath.Separator) + "authorized_keys"

	if _, ask := Ask(path); !ask {
		t.Errorf("a path of %d characters through a link to the SSH folder was not asked about", len(path))
	}
}
