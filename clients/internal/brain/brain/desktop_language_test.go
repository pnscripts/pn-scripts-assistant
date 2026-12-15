package brain

import (
	"os"
	"pn-scripts-assistant/internal/syslang"
	"testing"
)

// englishDesktop makes the tests' desktop English. A test about another
// language sets it itself, with t.Setenv; the language is read from those
// variables on every system, so Windows and macOS mean the same as Linux.
func englishDesktop() {
	syslang.Read = syslang.FromEnv

	for k, v := range map[string]string{"LANGUAGE": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "en_US.UTF-8"} {
		os.Setenv(k, v)
	}
}

func TestMain(m *testing.M) {
	englishDesktop()

	os.Exit(m.Run())
}
