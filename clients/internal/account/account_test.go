package account

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// listedHome is the home folder the system's own list of accounts names,
// which no variable moves: the account these tests really run under.
func listedHome(t *testing.T) string {
	t.Helper()

	listed, err := user.Current()
	if err != nil || listed.HomeDir == "" {
		t.Skip("this system does not say whose account this is")
	}

	return filepath.Clean(listed.HomeDir)
}

/*
 * The fault of 08.12.2026: a test wrote where the program writes for
 * anybody, and that was the settings folder of the account the tests ran
 * under. In a test binary every folder of the account is a scratch one.
 */
func TestInATestTheAccountIsSomewhereElse(t *testing.T) {
	scratch, yes := InATest()
	if !yes || scratch == "" {
		t.Fatal("a test binary is not told its account was moved away")
	}

	real := listedHome(t)

	home, err := Home()
	if err != nil {
		t.Fatal(err)
	}

	config, err := ConfigDir()
	if err != nil {
		t.Fatal(err)
	}

	cache, err := CacheDir()
	if err != nil {
		t.Fatal(err)
	}

	for what, got := range map[string]string{"the home folder": home, "the settings folder": config, "the cache": cache} {
		if !strings.HasPrefix(got, scratch+string(filepath.Separator)) {
			t.Errorf("%s is %s, outside the scratch folder %s", what, got, scratch)
		}

		if got == real || strings.HasPrefix(got, real+string(filepath.Separator)) && !strings.HasPrefix(scratch, real) {
			t.Errorf("%s is %s, inside the account's own %s", what, got, real)
		}
	}

	if info, err := os.Stat(home); err != nil || !info.IsDir() {
		t.Errorf("the scratch home folder does not exist: %v", err)
	}

	// What the tests start inherits it, and reaches none of the account's
	// own services.
	if os.Getenv("HOME") != home || os.Getenv("USERPROFILE") != home {
		t.Errorf("HOME is %q and USERPROFILE %q, want both %q", os.Getenv("HOME"), os.Getenv("USERPROFILE"), home)
	}

	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if v := os.Getenv(name); v != "" {
			t.Errorf("%s is still %q in a test", name, v)
		}
	}

	if os.Getenv(TestMark) != scratch {
		t.Errorf("%s is %q, want the scratch folder %q", TestMark, os.Getenv(TestMark), scratch)
	}
}

// A test that says where the folders are is followed, as it always was:
// naming a home moves the settings and the cache with it.
func TestATestThatNamesAHomeIsFollowed(t *testing.T) {
	given := t.TempDir()

	t.Setenv("HOME", given)
	t.Setenv("USERPROFILE", given)

	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", filepath.Join(given, "AppData", "Roaming"))
		t.Setenv("LOCALAPPDATA", filepath.Join(given, "AppData", "Local"))
	}

	if home, _ := Home(); home != given {
		t.Errorf("the home folder is %q, want the one the test named, %q", home, given)
	}

	if Env("HOME") != given {
		t.Errorf("HOME reads %q, want %q", Env("HOME"), given)
	}

	for what, got := range map[string]func() (string, error){"settings": ConfigDir, "cache": CacheDir} {
		dir, err := got()
		if err != nil || !strings.HasPrefix(dir, given+string(filepath.Separator)) {
			t.Errorf("the %s folder is %q (%v), not under the home the test named", what, dir, err)
		}
	}

	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		elsewhere := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", elsewhere)

		if dir, _ := ConfigDir(); dir != elsewhere || Env("XDG_CONFIG_HOME") != elsewhere {
			t.Errorf("the settings folder is %q, want the XDG_CONFIG_HOME the test named, %q", dir, elsewhere)
		}
	}
}

// The account's own folders are refused even when a test puts them back.
func TestTheAccountsOwnFoldersAreRefusedEvenWhenPutBack(t *testing.T) {
	real := listedHome(t)
	scratch, _ := InATest()

	t.Setenv("HOME", real)
	t.Setenv("USERPROFILE", real)

	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", filepath.Join(real, "AppData", "Roaming"))
		t.Setenv("LOCALAPPDATA", filepath.Join(real, "AppData", "Local"))
	} else {
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(real, ".config"))
		t.Setenv("XDG_CACHE_HOME", filepath.Join(real, ".cache"))
		t.Setenv("XDG_DATA_HOME", filepath.Join(real, ".local", "share"))
	}

	for what, got := range map[string]func() (string, error){"home": Home, "settings": ConfigDir, "cache": CacheDir} {
		dir, err := got()
		if err != nil || !strings.HasPrefix(dir, scratch+string(filepath.Separator)) {
			t.Errorf("the %s folder is %q (%v): the account's own was handed out", what, dir, err)
		}
	}

	if got := Env("HOME"); got == real {
		t.Errorf("HOME reads as the account's own, %q", got)
	}

	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "APPDATA", "LOCALAPPDATA"} {
		if got := Env(name); got != "" && strings.HasPrefix(got, real) && !strings.HasPrefix(scratch, real) {
			t.Errorf("%s reads as the account's own, %q", name, got)
		}
	}
}

// Env is for the variables that move the account and for no other.
func TestEnvReadsOnlyTheVariablesThatMoveTheAccount(t *testing.T) {
	t.Setenv("PATH", "/somewhere")

	if Env("PATH") != "" || Moves("PATH") {
		t.Error("Env reads a variable that does not move the account")
	}

	for _, name := range Variables() {
		if !Moves(name) {
			t.Errorf("%s is listed and not read", name)
		}
	}
}

/*
 * The Go tools a test starts keep their caches. Without that a test that
 * builds a stand-in program compiles the whole program again into an
 * empty cache, and looks for its modules in a folder that has none.
 */
func TestTheGoToolsATestStartsKeepTheirCaches(t *testing.T) {
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go tool on PATH: this test binary was started by hand")
	}

	scratch, _ := InATest()

	out, err := exec.Command(goTool, "env", "GOCACHE", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Fields(string(out))
	if len(lines) != 2 {
		t.Fatalf("go env said %q", out)
	}

	for i, name := range []string{"GOCACHE", "GOMODCACHE"} {
		if strings.HasPrefix(lines[i], scratch) {
			t.Errorf("%s is %s, inside the scratch account: the tools would start from nothing", name, lines[i])
		}
	}
}

/*
 * A test that starts its own binary as a stand-in for a program (how the
 * tests of closing a program in start their launcher) gave it the
 * variables that program is to have: that is not a test run, and nothing
 * is moved.
 */
func TestATestBinaryStartedAsAProgramIsNotATestRun(t *testing.T) {
	for args, want := range map[string]bool{
		"x.test":                            true,
		"x.test -test.run=^TestOne$":        true,
		"x.test -test.paniconexit0 -test.v": true,
		"x.test --pn-closed 3 /tmp/x --":    false,
		"x.test serve":                      false,
	} {
		if got := aTestRun(strings.Fields(args)); got != want {
			t.Errorf("%q: a test run is %v, want %v", args, got, want)
		}
	}
}

const helperEnv = "PN_ACCOUNT_TEST_HELPER"

// TestHelperSaysWhereTheAccountIs is not a test: it is this test binary
// started again by the two tests below, to say where it finds the account.
func TestHelperSaysWhereTheAccountIs(t *testing.T) {
	if os.Getenv(helperEnv) == "" {
		return
	}

	home, _ := Home()
	config, _ := ConfigDir()

	if err := os.WriteFile(os.Getenv(helperEnv), []byte(home+"\n"+config+"\n"+os.Getenv("HOME")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func askAgain(t *testing.T, env []string) (home, config, homeVariable string) {
	t.Helper()

	said := filepath.Join(t.TempDir(), "said")

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperSaysWhereTheAccountIs$")
	cmd.Env = append(env, helperEnv+"="+said)

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the test binary started again: %v\n%s", err, out)
	}

	raw, err := os.ReadFile(said)
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(string(raw), "\n")

	return lines[0], lines[1], lines[2]
}

// without is the environment less the named variables.
func without(env []string, names ...string) []string {
	var out []string

next:
	for _, kv := range env {
		for _, name := range names {
			if strings.HasPrefix(strings.ToUpper(kv), strings.ToUpper(name)+"=") {
				continue next
			}
		}

		out = append(out, kv)
	}

	return out
}

/*
 * A fresh test binary started with HOME and the rest naming a folder (as
 * `go test` starts every one of them with the account's own) moves away
 * from it before anything runs, and leaves it as it was.
 */
func TestATestBinaryMovesAwayFromTheAccountItWasStartedWith(t *testing.T) {
	started := t.TempDir()

	env := without(os.Environ(), append(Variables(), TestMark)...)
	env = append(env,
		"HOME="+started, "USERPROFILE="+started,
		"XDG_CONFIG_HOME="+filepath.Join(started, ".config"), "XDG_DATA_HOME="+filepath.Join(started, ".local", "share"),
		"XDG_CACHE_HOME="+filepath.Join(started, ".cache"), "XDG_STATE_HOME="+filepath.Join(started, ".local", "state"),
		"APPDATA="+filepath.Join(started, "AppData", "Roaming"), "LOCALAPPDATA="+filepath.Join(started, "AppData", "Local"),
	)

	home, config, homeVariable := askAgain(t, env)

	for what, got := range map[string]string{"the home folder": home, "the settings folder": config, "HOME for what it starts": homeVariable} {
		if got == "" || got == started || strings.HasPrefix(got, started+string(filepath.Separator)) {
			t.Errorf("%s is %q: still the account the test binary was started with (%s)", what, got, started)
		}
	}

	if left, _ := os.ReadDir(started); len(left) != 0 {
		t.Errorf("the account it was started with has %d new entries: %s", len(left), left[0].Name())
	}
}

// A test that runs its own binary again with a home of its choosing is
// followed there too: by then whatever HOME says was chosen by a test.
func TestATestBinaryStartedAgainByATestKeepsWhatItWasGiven(t *testing.T) {
	given := t.TempDir()

	env := without(os.Environ(), "HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA")
	env = append(env, "HOME="+given, "USERPROFILE="+given,
		"APPDATA="+filepath.Join(given, "AppData", "Roaming"), "LOCALAPPDATA="+filepath.Join(given, "AppData", "Local"))

	home, config, _ := askAgain(t, env)

	if home != given || !strings.HasPrefix(config, given+string(filepath.Separator)) {
		t.Errorf("started again with the home %q, it found %q and settings in %q", given, home, config)
	}
}
