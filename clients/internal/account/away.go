package account

import (
	"bufio"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

/*
 * TestMark is set in a test binary once the account was moved away, to
 * the scratch folder it was moved to.
 *
 * It is how a program started by a test knows the folders it was given
 * are not the account's own: a test binary that finds the mark (a test
 * running itself again as a helper) keeps what it was given, because
 * whatever HOME says by then was chosen by a test.
 */
const TestMark = "PN_SCRIPTS_ASSISTANT_TEST_ACCOUNT"

type moved struct {
	// yes is whether this process moved away, or was started by one that
	// did.
	yes bool

	root string

	/*
	 * The account's own answers, so they can be refused even if something
	 * puts them back: what the process started with, and what the system's
	 * own list of accounts says, which no variable moves.
	 */
	refused map[string]bool
	realEnv map[string]string
}

var away moved

func init() {
	if testing.Testing() && aTestRun(os.Args) {
		away.leave()
	}
}

/*
 * aTestRun reports whether a test binary was started to run tests.
 *
 * It is, unless its first argument is something other than one of the
 * testing package's own ("-test.run=..."), which `go test` always gives
 * and a person running the binary by hand gives or leaves out. The other
 * case is a test using its own binary as a stand-in for a program: the
 * tests of closing a program in start it again as the small launcher that
 * shuts itself in and becomes the program, with exactly the variables
 * that program is to have. Those were chosen by a test, and are left.
 */
func aTestRun(args []string) bool {
	return len(args) < 2 || strings.HasPrefix(args[1], "-test.")
}

/*
 * leave moves the account away for this process and all it starts.
 *
 * HOME (and USERPROFILE) name a scratch folder. The XDG variables are
 * taken away rather than pointed somewhere, so a test that sets HOME
 * alone still moves everything, as it always did; on Windows the two
 * AppData variables have no such fallback and are pointed into the
 * scratch home. The session bus and the run folder go too: through them
 * a test would reach the account's own keyring, its systemd units and
 * its sound server, none of which live under HOME.
 *
 * The Go tools a test starts (building a stand-in program) keep the
 * caches they had: they are told where those were by name.
 */
func (m *moved) leave() {
	m.yes = true
	m.refused = map[string]bool{}
	m.realEnv = map[string]string{}

	if listed, err := user.Current(); err == nil && listed.HomeDir != "" {
		m.refuse(listed.HomeDir)

		for _, under := range foldersUnder(listed.HomeDir) {
			m.refuse(under)
		}
	}

	if already := os.Getenv(TestMark); already != "" {
		m.root = already

		return
	}

	realHome, _ := os.UserHomeDir()
	realConfig, _ := os.UserConfigDir()
	realCache, _ := os.UserCacheDir()

	m.refuse(realHome)
	m.refuse(realConfig)
	m.refuse(realCache)

	for _, name := range Variables() {
		m.realEnv[name] = os.Getenv(name)
	}

	m.root = scratchFolder()
	home := filepath.Join(m.root, "home")

	// Made now, private to this account: a home folder exists.
	_ = os.MkdirAll(home, 0o700)

	keepGoTools(realHome, realConfig, realCache)

	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)

	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		os.Unsetenv(name)
	}

	if runtime.GOOS == "windows" {
		os.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
		os.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	} else {
		os.Unsetenv("APPDATA")
		os.Unsetenv("LOCALAPPDATA")
	}

	os.Setenv(TestMark, m.root)
}

/*
 * scratchFolder is a folder for this one process.
 *
 * Under `go test` the test binary sits in go's own work folder, which go
 * removes when the run ends: a folder beside the binary leaves nothing
 * behind. A test binary somebody built and runs by hand has no such
 * place and gets a folder in the temporary directory.
 */
func scratchFolder() string {
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)

		if strings.HasPrefix(filepath.Base(filepath.Dir(dir)), "go-build") {
			if made, err := os.MkdirTemp(dir, "account-"); err == nil {
				return made
			}
		}
	}

	if made, err := os.MkdirTemp("", "pn-scripts-assistant-test-account-"); err == nil {
		return made
	}

	// No temporary folder can be made at all: a name nothing has, so
	// writing fails rather than lands in the account.
	return filepath.Join(os.TempDir(), "pn-scripts-assistant-test-account-none", "none")
}

/*
 * keepGoTools names, for the Go tools a test starts, the places they
 * would otherwise work out from the home folder: with the home moved,
 * `go build` would compile the whole program again into an empty cache
 * and look for modules that are not there.
 *
 * Only what is not already said, in the environment or in go's own
 * settings file.
 */
func keepGoTools(home, config, cache string) {
	said := map[string]bool{}

	env := os.Getenv("GOENV")
	if env == "" && config != "" {
		env = filepath.Join(config, "go", "env")
		os.Setenv("GOENV", env)
	}

	if f, err := os.Open(env); err == nil {
		lines := bufio.NewScanner(f)

		for lines.Scan() {
			if name, _, ok := strings.Cut(lines.Text(), "="); ok {
				said[strings.TrimSpace(name)] = true
			}
		}

		f.Close()
	}

	if os.Getenv("GOCACHE") == "" && !said["GOCACHE"] && cache != "" {
		os.Setenv("GOCACHE", filepath.Join(cache, "go-build"))
	}

	if os.Getenv("GOPATH") == "" && !said["GOPATH"] && home != "" {
		os.Setenv("GOPATH", filepath.Join(home, "go"))
	}
}

func (m *moved) refuse(path string) {
	if path != "" {
		m.refused[filepath.Clean(path)] = true
	}
}

// isTheAccounts reports whether path is one of the account's own answers.
func (m *moved) isTheAccounts(path string) bool {
	return path != "" && m.refused[filepath.Clean(path)]
}

// foldersUnder are the settings and cache folders of a home folder, on
// this system.
func foldersUnder(home string) []string {
	switch runtime.GOOS {
	case "windows":
		return []string{filepath.Join(home, "AppData", "Roaming"), filepath.Join(home, "AppData", "Local")}
	case "darwin", "ios":
		return []string{filepath.Join(home, "Library", "Application Support"), filepath.Join(home, "Library", "Caches")}
	}

	return []string{
		filepath.Join(home, ".config"), filepath.Join(home, ".cache"),
		filepath.Join(home, ".local", "share"), filepath.Join(home, ".local", "state"),
	}
}

func (m *moved) home() string { return filepath.Join(m.root, "home") }

func (m *moved) config() string { return foldersUnder(m.home())[0] }

func (m *moved) cache() string { return foldersUnder(m.home())[1] }
