package paths

import (
	"os"
	"testing"

	"pn-scripts-assistant/internal/brain/finder"
)

/*
 * Every folder these tests make is under the system's temporary folder,
 * and every one of them stands for a place a person keeps a brain (a
 * drive, the home folder). So the temporary folders are said to be
 * elsewhere for this package; the tests about a brain that really is in
 * a temporary folder name theirs (asTemporary).
 */
func TestMain(m *testing.M) {
	finder.TemporaryBases = func() []string { return []string{"/nowhere-temporary"} }

	os.Exit(m.Run())
}

// asTemporary makes dir a temporary folder for one test.
func asTemporary(t *testing.T, dir string) {
	t.Helper()

	was := finder.TemporaryBases
	finder.TemporaryBases = func() []string { return []string{dir} }

	t.Cleanup(func() { finder.TemporaryBases = was })
}
