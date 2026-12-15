package setup

import (
	"os"
	"testing"

	"pn-scripts-assistant/internal/syslang"
)

// The tests choose the desktop's language with the locale variables, on
// every system: on Windows and macOS the system's own language would win.
func TestMain(m *testing.M) {
	syslang.Read = syslang.FromEnv

	os.Exit(m.Run())
}
