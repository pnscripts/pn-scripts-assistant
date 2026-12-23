package copies

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

/*
 * A copy carries the memory and the settings, and no answer anybody gave
 * (advisory sweep, 2.0.2: a copy or an export that carried decisions
 * already made, which then held wherever it was opened).
 *
 * The brain here has, beside its memory, every file of standing answers a
 * brain keeps: what it may do without asking, which devices are let in,
 * what was said to be no secret, the key of the tunnel, what other
 * programs may ask, an office's seat, and a file nobody has thought of
 * yet. The copy made of it holds exactly the files named below and
 * nothing else. A file added to a copy later fails this test, so that
 * somebody decides whether it is an answer.
 */
func TestACopyCarriesNoAnswerAnybodyGave(t *testing.T) {
	root, db := brain(t)

	os.WriteFile(filepath.Join(root, "brain.born"), []byte("2.0.2\n"), 0o600)
	os.WriteFile(filepath.Join(root, "vault.json"), []byte(`{"version":1}`), 0o600)

	answers := []string{
		"permissions.json", "protected.json", "paired.json", "tunnel.json", "office.json",
		"outside.json", "programs.json", "terms.json", "routines.json", "something-new.json",
		filepath.Join("mcp", "servers.json"), filepath.Join("mcp", "secrets.json"),
		filepath.Join("skills", ".disabled.json"),
	}

	for _, name := range answers {
		at := filepath.Join(root, name)

		os.MkdirAll(filepath.Dir(at), 0o700)

		if err := os.WriteFile(at, []byte(`{"run_command":"always","allow":["*"]}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	dir := filepath.Join(t.TempDir(), "backup")

	if _, err := Write(context.Background(), db, root, dir); err != nil {
		t.Fatal(err)
	}

	var holds []string

	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && path != dir {
			rel, _ := filepath.Rel(dir, path)
			holds = append(holds, filepath.ToSlash(rel))
		}

		return nil
	})

	sort.Strings(holds)

	want := []string{Marker, "brain.born", "brain.conf", "brain.sqlite", "copies.json", "vault.json"}
	sort.Strings(want)

	// The list of places is only there when the brain has one.
	if got := strings.Join(holds, " "); got != strings.Join(want, " ") && got != strings.Replace(strings.Join(want, " "), " copies.json", "", 1) {
		t.Errorf("a copy holds\n  %s\nand is to hold only\n  %s", got, strings.Join(want, " "))
	}

	// And made into the brain, it still has none of them.
	if err := Use(dir); err != nil {
		t.Fatal(err)
	}

	for _, name := range answers {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("the brain made from a copy has %s", name)
		}
	}
}
