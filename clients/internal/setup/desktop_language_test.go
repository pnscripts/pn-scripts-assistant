package setup

import (
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/syslang"
)

// temporary is the temporary folder of these tests.
var temporary = filepath.Join(os.TempDir(), "nowhere-temporary")

// The tests choose the desktop's language with the locale variables, on
// every system: on Windows and macOS the system's own language would win.
func TestMain(m *testing.M) {
	syslang.Read = syslang.FromEnv

	// The folders these tests make stand for a person's: they are under the
	// system's temporary folder, where a brain is not kept.
	finder.TemporaryBases = func() []string { return []string{temporary} }

	os.Exit(m.Run())
}
