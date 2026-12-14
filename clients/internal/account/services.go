package account

import (
	"os"
	"path/filepath"
)

/*
 * UsualOllama is where Ollama answers on this computer when nobody said
 * otherwise.
 *
 * The Ollama that is running there is its person's: their models, loaded
 * into their memory. A test asks nothing of it. It is told an address on
 * this computer where nothing answers, so what it asks is refused at once,
 * which is also what happens on a machine with no Ollama at all (where the
 * tests are run before a release). A test that needs an Ollama starts a
 * stand-in and names it.
 */
func UsualOllama() string { return usualOllama(away.yes || startedByATest()) }

/*
 * startedByATest reports whether this is the program itself, started by
 * a test binary that moved away (a test that builds the program and runs
 * it): the variable it leaves names a folder it made. The program run
 * by a test is no more to ask the person's Ollama than the test is.
 */
func startedByATest() bool {
	mark := os.Getenv(TestMark)
	if mark == "" {
		return false
	}

	_, err := os.Stat(filepath.Join(mark, leftBy))

	return err == nil
}

func usualOllama(inATest bool) string {
	if inATest {
		// The port of a service nobody has run for decades (tcpmux).
		return "http://127.0.0.1:1"
	}

	return "http://127.0.0.1:" + "11434"
}

/*
 * Services are variables that name a service of the account's: another
 * Ollama than the usual one. Set in somebody's shell, a test would ask it,
 * so they are taken away with the rest. A test that sets one is followed.
 */
func Services() []string {
	return []string{"OLLAMA_BASE_URL", "OLLAMA_HOST"}
}

func (m *moved) leaveServices() {
	for _, name := range Services() {
		os.Unsetenv(name)
	}
}
