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

/*
 * A protected folder is asked about as itself, not only what is in it
 * (review of 2.0.2, pass 2). The rules name folders with their slash
 * ("/.ssh/"), and a path to the folder has none: the folder by its own
 * name, a link to it, the link with a slash or a dot after it, and the
 * way back up from inside it were all nobody's business. A build "into"
 * such a path fills the folder.
 */
func TestAProtectedFolderIsAskedAboutAsItself(t *testing.T) {
	fresh(t)

	home := t.TempDir()
	project := filepath.Join(home, "project")
	keys := filepath.Join(home, ".ssh")

	for _, dir := range []string{project, filepath.Join(keys, "sub"), filepath.Join(home, "plain")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	k := filepath.Join(project, "k")
	if err := os.Symlink(keys, k); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	ks := filepath.Join(project, "ks")
	os.Symlink(filepath.Join(keys, "sub"), ks)

	sep := string(filepath.Separator)

	for what, path := range map[string]string{
		"the folder by its own name":          keys,
		"a link to the folder":                k,
		"the link with a slash after it":      k + sep,
		"the link with a dot after it":        k + sep + ".",
		"up from a link to a folder inside":   ks + sep + "..",
		"the folder through its own two dots": keys + sep + "sub" + sep + "..",
	} {
		if _, ask := Ask(path); !ask {
			t.Errorf("%s was not asked about (%s)", what, path)
		}
	}

	// A folder that is nobody's secret, and a link to one, are not.
	p := filepath.Join(project, "p")
	os.Symlink(filepath.Join(home, "plain"), p)

	for what, path := range map[string]string{
		"an ordinary folder":           filepath.Join(home, "plain"),
		"a link to an ordinary folder": p,
		"the project":                  project,
		"the home folder":              home,
	} {
		if rule, ask := Ask(path); ask {
			t.Errorf("%s was asked about as %q (%s)", what, rule.ID, path)
		}
	}
}

/*
 * The walk costs one look a name, and none at all behind a name that is
 * not there (review of 2.0.2, pass 2). Under the cap it had become slower
 * than before: every name was joined onto the whole path walked so far
 * and looked up, so a text of 32 000 characters took seconds and a call
 * with ten of them minutes.
 */
func TestTheWalkOfAPathAsLongAsTheCapIsQuick(t *testing.T) {
	fresh(t)

	home := t.TempDir()

	texts := map[string]string{
		"a source file that begins with a comment": ("/* a comment */\n" + strings.Repeat("int a = b / c; // half\n", 1500))[:32000],
		"a path of sixteen thousand names":         strings.Repeat("/a", 16000),
		"the same under a folder that is there":    home + strings.Repeat("/a", 15000),
		"ups and downs through nothing":            home + strings.Repeat("/a/..", 6000),
	}

	began := time.Now()

	for what, text := range texts {
		one := time.Now()

		for i := 0; i < 10; i++ {
			followed(text)
		}

		if took := time.Since(one); took > 2*time.Second {
			t.Errorf("%s (%d characters): ten walks took %s", what, len(text), took.Round(time.Millisecond))
		}
	}

	// And asked about as a call's argument, whatever the cap is here.
	for _, text := range texts {
		for i := 0; i < 10; i++ {
			Ask(text)
		}
	}

	if took := time.Since(began); took > 8*time.Second {
		t.Errorf("forty texts as long as the cap took %s to be asked about", took.Round(time.Millisecond))
	}

	// A text longer than this system opens as a path is not walked at all.
	if longestPath > 4096 && filepath.Separator == '/' {
		t.Errorf("the cap is %d characters where no path longer than 4096 can be opened", longestPath)
	}
}
