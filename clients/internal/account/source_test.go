package account

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

/*
 * asksTheSystem is every way a Go file asks where the account is, or
 * reaches its services, without going through this package.
 */
var asksTheSystem = regexp.MustCompile(
	`\bos\.User(Home|Config|Cache)Dir\(` +
		`|\buser\.(Current|Lookup|LookupId)\(` +
		`|\bos\.(Getenv|LookupEnv)\("(HOME|USERPROFILE|HOMEPATH|HOMEDRIVE|APPDATA|LOCALAPPDATA|XDG_(CONFIG|DATA|CACHE|STATE)_HOME|XDG_RUNTIME_DIR|DBUS_SESSION_BUS_ADDRESS)"\)` +
		`|\bos\.ExpandEnv\(`)

/*
 * readsByAName is a variable read by a name that is not written there:
 * a name this test cannot read, so it cannot know the variable is not one
 * of the account's.
 */
var readsByAName = regexp.MustCompile(`\bos\.(Getenv|LookupEnv)\([^")]|\bsyscall\.Getenv\(`)

/*
 * allowedByAName is every file that does, with how many times and what
 * the names are. None is one of account.Variables: those are read through
 * account.Env.
 */
var allowedByAName = map[string]int{
	// The variable asked for, after it was checked to be one of them; the
	// mark a moved test binary leaves; what the account was, to refuse it.
	"internal/account/account.go":  1,
	"internal/account/away.go":     2,
	"internal/account/services.go": 1,

	// The program's settings by their names (BRAIN_..., the address it
	// serves at), each a key of the settings file.
	"internal/brain/config/config.go": 4,
	"cmd/cli/main.go":                 1,

	// The desktop's language, LC_MESSAGES then LANG, for the setup page.
	"internal/setup/i18n.go": 1,

	// What a program closed in is told: its user, its language, its Go
	// caches. The account's own folders among them go through account.Env.
	"internal/brain/sandbox/sandbox.go": 1,

	// Constants that name a test's own switch.
	"internal/brain/vault/keyring.go":   1,
	"internal/brain/brain/askclaude.go": 1,
	"internal/brain/latest/latest.go":   1,
	"internal/brain/storage/given.go":   1,
}

/*
 * allowedToAsk is every file of the program that asks the system itself,
 * with how many times. This package and one name lookup: a new line here is
 * a new way for a test to reach the account it runs under, and needs the
 * same care as the two files below.
 */
var allowedToAsk = map[string]int{
	"internal/account/account.go": 3,
	"internal/account/away.go":    4,

	// The name of whoever owns a process, for the list of what is running:
	// a name, never a folder.
	"internal/brain/machine/processes_linux.go": 1,
}

/*
 * Nothing but this package asks the system where the account is. So what
 * holds here holds for every package, and for one added tomorrow: its
 * code cannot name the account's folders without coming through here,
 * where a test is handed scratch ones.
 */
func TestNothingElseAsksWhereTheAccountIs(t *testing.T) {
	root := filepath.Join("..", "..")
	found := map[string]int{}
	byName := map[string]int{}

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(root, path)

		for _, line := range strings.Split(string(raw), "\n") {
			code := strings.TrimSpace(line)

			// Words about it are not it.
			if strings.HasPrefix(code, "//") || strings.HasPrefix(code, "*") || strings.HasPrefix(code, "/*") {
				continue
			}

			found[filepath.ToSlash(rel)] += len(asksTheSystem.FindAllString(line, -1))
			byName[filepath.ToSlash(rel)] += len(readsByAName.FindAllString(line, -1))
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for file, n := range found {
		if n != allowedToAsk[file] {
			t.Errorf("%s asks the system where the account is %d times, and %d are allowed. "+
				"Use account.Home, account.ConfigDir, account.CacheDir or account.Env instead of package os: "+
				"through them a test is handed scratch folders, never the account's own (internal/account)",
				file, n, allowedToAsk[file])
		}
	}

	for file := range allowedToAsk {
		if _, still := found[file]; !still {
			t.Errorf("%s is allowed to ask and is gone: take it off the list", file)
		}
	}

	for file, n := range byName {
		if n != allowedByAName[file] {
			t.Errorf("%s reads a variable by a name that is not written there %d times, and %d are allowed. "+
				"If the name can be one of the account's (HOME, the XDG folders: account.Variables), read it with account.Env. "+
				"If it cannot, add the file to allowedByAName (internal/account/source_test.go) and say what the names are",
				file, n, allowedByAName[file])
		}
	}

	for file, n := range allowedByAName {
		if byName[file] != n {
			t.Errorf("%s is allowed %d such reads and has %d: correct the list", file, n, byName[file])
		}
	}
}

/*
 * Every test binary of the program has this package in it, so every one
 * of them moves the account away before its first test: a package whose
 * own code never asks where the account is can still start a program that
 * does, or write through a shell.
 *
 * A package that does not get it through what it imports says so in one
 * line of a test file. This test names the package that has neither, on
 * the day it is added.
 */
func TestEveryTestBinaryMovesTheAccountAway(t *testing.T) {
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go tool on PATH: this test binary was started by hand")
	}

	cmd := exec.Command(goTool, "list", "-test", "-f", `{{.ImportPath}}|{{join .Deps ","}}`, "./...")
	cmd.Dir = filepath.Join("..", "..")

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}

	const self = "pn-scripts-assistant/internal/account"

	var without []string

	binaries := 0

	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		name, deps, _ := strings.Cut(line, "|")

		// The test binary of a package is listed as "<package>.test".
		if !strings.HasSuffix(name, ".test") {
			continue
		}

		binaries++

		if name == self+".test" {
			continue
		}

		if !strings.Contains(","+deps+",", ","+self+",") {
			without = append(without, strings.TrimSuffix(name, ".test"))
		}
	}

	if binaries < 100 {
		t.Fatalf("go list named %d test binaries: the listing is not what this test reads", binaries)
	}

	sort.Strings(without)

	for _, pkg := range without {
		t.Errorf("the tests of %s run with the account they were started under. Add a test file to it with the one line\n"+
			"\timport _ %q\nso they are moved away from it (see internal/account)", pkg, self)
	}

	if len(without) > 0 {
		fmt.Fprintf(os.Stderr, "%d packages\n", len(without))
	}
}

/*
 * One test takes back what its binary was started with: the keyring test
 * that is run by hand in a session of its own. A second caller would be
 * a test told where the account's session is.
 */
func TestOnlyTheKeyringTestTakesTheSessionBack(t *testing.T) {
	allowed := map[string]int{"internal/brain/vault/keyring_linux_test.go": 1}
	found := map[string]int{}
	root := filepath.Join("..", "..")

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(root, path)

		if n := strings.Count(string(raw), "account."+"BackIn("); n > 0 {
			found[filepath.ToSlash(rel)] = n
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for file, n := range found {
		if n != allowed[file] {
			t.Errorf("%s takes back what the test binary was started with %d times, and %d are allowed", file, n, allowed[file])
		}
	}

	for file := range allowed {
		if found[file] == 0 {
			t.Errorf("%s is allowed to and does not: take it off the list", file)
		}
	}
}

/*
 * Where Ollama usually answers on this computer is written in one place,
 * package account, which gives a test an address where nothing answers:
 * the Ollama that is really running is its person's, with their models
 * loaded, and a test asks nothing of it. Found on 14.12.2026: a test of
 * every tool was answered by the Ollama of the account it ran under.
 */
func TestTheUsualOllamaAddressIsWrittenInOnePlace(t *testing.T) {
	usual := "127.0.0.1:" + "11434"
	root := filepath.Join("..", "..")

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)

		// A stand-in program of a test is not the program.
		if strings.Contains(rel, "/testdata/") {
			return nil
		}

		for _, line := range strings.Split(string(raw), "\n") {
			code := strings.TrimSpace(line)

			if strings.HasPrefix(code, "//") || strings.HasPrefix(code, "*") || strings.HasPrefix(code, "/*") {
				continue
			}

			if strings.Contains(line, usual) && rel != "internal/account/services.go" {
				t.Errorf("%s names the address Ollama usually answers at. Use account.UsualOllama(): a test is given one where nothing answers", rel)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
