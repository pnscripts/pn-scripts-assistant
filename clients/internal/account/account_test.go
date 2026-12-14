package account

import (
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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
 * A test binary is a test run however it was started: by `go test`, or
 * by hand with a test's name, with two dashes, with a flag it does not
 * have. Only the launcher of package sandbox, which a test starts as its
 * own binary with the variables a program is to have, is not.
 */
func TestATestBinaryIsATestRunHoweverItWasStarted(t *testing.T) {
	for args, want := range map[string]bool{
		"x.test":                            true,
		"x.test -test.run=^TestOne$":        true,
		"x.test -test.paniconexit0 -test.v": true,
		"x.test TestOne":                    true,
		"x.test --test.run=TestOne":         true,
		"x.test -v":                         true,
		"x.test serve":                      true,
		"x.test __pn_enclose /tmp/x 1 0 /tmp/x -- probe": false,
		"x.test __pn_confine 1 /tmp/x -- probe":          false,
	} {
		if got := aTestRun(strings.Fields(args)); got != want {
			t.Errorf("%q: a test run is %v, want %v", args, got, want)
		}
	}
}

const helperEnv = "PN_ACCOUNT_TEST_HELPER"

// servicesEnv makes it say what it was told of the account's services.
const servicesEnv = "PN_ACCOUNT_TEST_SERVICES"

/*
 * TestMain makes this test binary, started again by the tests below, say
 * where it finds the account and end there, whatever it was started with.
 *
 * In TestMain and not in a test, because one of the ways a person starts
 * a test binary by hand is with a test's name and no flag, and then every
 * test runs: the tests below would start it again, and that again.
 */
func TestMain(m *testing.M) {
	if said := os.Getenv(servicesEnv); said != "" {
		told := ""
		for _, name := range Services() {
			told += os.Getenv(name)
		}

		_ = os.WriteFile(said, []byte(told), 0o600)
		_ = os.WriteFile(said+".usual", []byte(UsualOllama()), 0o600)

		os.Exit(0)
	}

	said := os.Getenv(helperEnv)
	if said == "" {
		os.Exit(m.Run())
	}

	home, _ := Home()
	config, _ := ConfigDir()

	named := ""
	for _, name := range Named() {
		named += os.Getenv(name)
	}

	if err := os.WriteFile(said, []byte(home+"\n"+config+"\n"+os.Getenv("HOME")+"\n"+named+"\n"), 0o600); err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}

	os.Exit(0)
}

func askAgain(t *testing.T, env []string) (home, config, homeVariable string) {
	t.Helper()

	home, config, homeVariable, _ = askAgainWith(t, env, "-test.run=^TestNone$")

	return home, config, homeVariable
}

// askAgainWith is askAgain started with the arguments given; named is
// what the variables of Named said, run together.
func askAgainWith(t *testing.T, env []string, args ...string) (home, config, homeVariable, named string) {
	t.Helper()

	said := filepath.Join(t.TempDir(), "said")

	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(env, helperEnv+"="+said)

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the test binary started again: %v\n%s", err, out)
	}

	raw, err := os.ReadFile(said)
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(string(raw), "\n")

	return lines[0], lines[1], lines[2], lines[3]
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

	home, config, homeVariable := askAgain(t, startedIn(started))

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

// startedIn is an environment as `go test` gives a test binary: an
// account of its own in the folder given, and nothing of a move.
func startedIn(started string) []string {
	env := without(os.Environ(), append(append(Variables(), Named()...), TestMark)...)

	return append(env,
		"HOME="+started, "USERPROFILE="+started,
		"XDG_CONFIG_HOME="+filepath.Join(started, ".config"), "XDG_DATA_HOME="+filepath.Join(started, ".local", "share"),
		"XDG_CACHE_HOME="+filepath.Join(started, ".cache"), "XDG_STATE_HOME="+filepath.Join(started, ".local", "state"),
		"APPDATA="+filepath.Join(started, "AppData", "Roaming"), "LOCALAPPDATA="+filepath.Join(started, "AppData", "Local"),
	)
}

func stillTheAccount(t *testing.T, what, got, started string) {
	t.Helper()

	if got == "" || got == started || strings.HasPrefix(got, started+string(filepath.Separator)) {
		t.Errorf("%s is %q: still the account the test binary was started with (%s)", what, got, started)
	}
}

/*
 * Run by hand, a test binary is given a test's name, or two dashes, where
 * `go test` gives "-test.run": it moves all the same. Found by review:
 * `./x.test TestOne` ran every test in the account it was started under.
 */
func TestATestBinaryRunByHandMovesAwayToo(t *testing.T) {
	for _, args := range [][]string{
		{"TestOne"},
		{"--test.run=^TestOne$"},
	} {
		started := t.TempDir()

		home, config, homeVariable, _ := askAgainWith(t, startedIn(started), args...)

		stillTheAccount(t, "started with "+args[0]+", the home folder", home, started)
		stillTheAccount(t, "started with "+args[0]+", the settings folder", config, started)
		stillTheAccount(t, "started with "+args[0]+", HOME for what it starts", homeVariable, started)
	}
}

/*
 * The variable a moved test binary sets for what it starts moves nothing
 * by itself. Left in a shell, or naming a folder no test binary made, it
 * is not believed, and the account is moved as if it were not there.
 */
func TestTheMarkAloneMovesNothingAndIsNotBelieved(t *testing.T) {
	for what, mark := range map[string]string{
		"a folder that is not there":     filepath.Join(t.TempDir(), "gone"),
		"a folder no test binary made":   t.TempDir(),
		"the account's own home, as set": "",
	} {
		started := t.TempDir()

		if mark == "" {
			mark = started
		}

		home, config, homeVariable := askAgain(t, append(startedIn(started), TestMark+"="+mark))

		stillTheAccount(t, what+": the home folder", home, started)
		stillTheAccount(t, what+": the settings folder", config, started)
		stillTheAccount(t, what+": HOME for what it starts", homeVariable, started)
	}
}

/*
 * What a shell says of the brain a person serves, of where their models
 * are and of another program's settings is not said to a test: each
 * names a folder of the account's that is not under its home.
 */
func TestATestIsNotToldWhereTheAccountsOtherFoldersAre(t *testing.T) {
	started := t.TempDir()
	env := startedIn(started)

	for _, name := range Named() {
		env = append(env, name+"="+filepath.Join(started, "theirs"))
	}

	if _, _, _, named := askAgainWith(t, env, "-test.run=^TestNone$"); named != "" {
		t.Errorf("a test binary was told %q", named)
	}

	if len(Named()) < 4 {
		t.Errorf("only %d such variables are taken away", len(Named()))
	}
}

/*
 * A test is told that Ollama usually answers where nothing does, and the
 * program is told where it does. What a shell says of another Ollama is
 * not said to a test either.
 */
func TestATestIsNotToldWhereOllamaReallyAnswers(t *testing.T) {
	if got := UsualOllama(); strings.HasSuffix(got, ":11434") || !strings.HasPrefix(got, "http://127.0.0.1:") {
		t.Errorf("in a test Ollama is said to answer at %s", got)
	}

	if got := usualOllama(false); got != "http://127.0.0.1:11434" {
		t.Errorf("the program is told Ollama usually answers at %s", got)
	}

	// Nothing answers there: asked, it is refused at once.
	conn, err := net.DialTimeout("tcp", strings.TrimPrefix(UsualOllama(), "http://"), 2*time.Second)
	if err == nil {
		conn.Close()
		t.Errorf("something answers at %s", UsualOllama())
	}

	started := t.TempDir()
	env := append(startedIn(started), "OLLAMA_BASE_URL=http://127.0.0.1:11434", "OLLAMA_HOST=127.0.0.1:11434")

	cmd := exec.Command(os.Args[0], "-test.run=^TestNone$")
	cmd.Env = append(env, servicesEnv+"="+filepath.Join(started, "said"))

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the test binary started again: %v\n%s", err, out)
	}

	if raw, _ := os.ReadFile(filepath.Join(started, "said")); string(raw) != "" {
		t.Errorf("a test binary was told of Ollama: %q", raw)
	}
}

/*
 * The program itself, started by a test that moved away, is told the
 * same as the test. Started by anybody else it is told where Ollama is,
 * whatever a variable says by itself.
 */
func TestTheProgramStartedByATestIsNotToldEither(t *testing.T) {
	mark, test := InATest()
	if !test {
		t.Fatal("this test binary has not moved away")
	}

	for what, c := range map[string]struct {
		mark string
		want string
	}{
		"started by a test":                   {mark, "http://127.0.0.1:1"},
		"started by a person":                 {"", "http://127.0.0.1:11434"},
		"the variable names any other folder": {t.TempDir(), "http://127.0.0.1:11434"},
	} {
		said := filepath.Join(t.TempDir(), "said")

		// The launcher's word first: a test binary that is not a test
		// run, which is the nearest thing here to the program.
		cmd := exec.Command(os.Args[0], StandInWord+"program")
		cmd.Env = append(without(os.Environ(), TestMark), servicesEnv+"="+said)

		if c.mark != "" {
			cmd.Env = append(cmd.Env, TestMark+"="+c.mark)
		}

		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", what, err, out)
		}

		if raw, _ := os.ReadFile(said + ".usual"); string(raw) != c.want {
			t.Errorf("%s: Ollama is said to answer at %q, want %s", what, raw, c.want)
		}
	}
}
