package brain

import (
	"os"
	"testing"
)

// englishDesktop makes the tests' desktop English. A test about another
// language sets it itself, with t.Setenv.
func englishDesktop() {
	for k, v := range map[string]string{"LANGUAGE": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "en_US.UTF-8"} {
		os.Setenv(k, v)
	}
}

func TestMain(m *testing.M) {
	englishDesktop()

	os.Exit(m.Run())
}
