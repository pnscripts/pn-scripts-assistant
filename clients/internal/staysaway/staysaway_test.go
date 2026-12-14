package staysaway

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/desktop"
	"pn-scripts-assistant/internal/brain/logs"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/storage"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/vault"
	"pn-scripts-assistant/internal/brain/vouch"
	"pn-scripts-assistant/internal/setup"
)

const (
	helper = "PN_STAYS_AWAY_HELPER"

	// The mark package account leaves once it moved the account away. Taken
	// out of what the helper is started with, so it starts as any test
	// binary does under `go test`: with the account's own folders.
	mark = "PN_SCRIPTS_ASSISTANT_TEST_ACCOUNT"
)

// The variables that say where the account is, and how its services are
// reached.
var theAccounts = []string{
	"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME",
	"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS",
}

/*
 * TestHelperDoesWhatTheProgramDoes is not a test of its own. It is this
 * test binary started again by the guard below, and it calls the program's
 * real functions without giving any of them a folder: the ones that write
 * into the account for anybody who runs the program.
 *
 * Each line it prints is one of those writes and where it went.
 */
func TestHelperDoesWhatTheProgramDoes(t *testing.T) {
	if os.Getenv(helper) == "" {
		return
	}

	t.Setenv("PN_SCRIPTS_ASSISTANT_DATA_ROOT", "")
	t.Setenv("PN_BRAIN_DATA_ROOT", "")

	did := func(what, where string) { fmt.Printf("DID %s: %s\n", what, where) }

	// Where the brain is, written down for the next start (the write that
	// reached the owner's settings folder on 08.12.2026).
	elsewhere, err := paths.Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	paths.Remember(elsewhere)

	settings, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}

	pointer := filepath.Join(settings, paths.Name, "last-root.json")
	if _, err := os.Stat(pointer); err != nil {
		t.Fatalf("where the brain is was not written down at all: %v", err)
	}

	did("remembered where the brain is", pointer)

	// A start with no brain anywhere: one is made in the home folder.
	paths.Forget()

	made, err := paths.FindOrCreate()
	if err != nil {
		t.Fatalf("no brain was made in the home folder: %v", err)
	}

	did("made a brain in the home folder", made.Path)

	if _, err := paths.Choose(t.TempDir()); err != nil {
		t.Fatal(err)
	}

	did("chose another folder for the brain", pointer)

	// Setup: the list of drives (each is tried by making the brain's folder
	// on it) and a folder typed by hand under "~".
	wizard, err := setup.New(filepath.Join(t.TempDir(), ".env"))
	if err != nil {
		t.Fatal(err)
	}

	go wizard.Serve(func() {})

	for _, ask := range []func() (*http.Response, error){
		func() (*http.Response, error) { return http.Get(wizard.URL() + "/state") },
		func() (*http.Response, error) {
			home, _ := os.UserHomeDir()

			return http.PostForm(wizard.URL()+"/choose-folder", url.Values{"path": {filepath.Join(home, "a brain here")}})
		},
	} {
		res, err := ask()
		if err != nil {
			t.Fatalf("setup did not answer: %v", err)
		}

		io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}

	did("setup tried the drives and a folder under the home", wizard.URL())

	// The key the assistant's answers are told by.
	place, err := vouch.Place()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := vouch.Keep(place); err != nil {
		t.Fatalf("the answers' key was not made: %v", err)
	}

	did("made the key of the answers", place)

	// The keyring: a key of a sealed brain.
	ring := vault.System()

	if err := ring.Set("00112233445566778899aabbccddeeff", []byte("not a real key")); err != nil {
		t.Fatalf("the keyring took no key: %v", err)
	}

	did("put a key in the keyring", ring.Name())

	// The drives of the computer, each tried by writing at its top.
	drives, err := storage.Drives("/")
	if err != nil {
		t.Fatal(err)
	}

	did("listed the drives", fmt.Sprint(len(drives)))

	// The log file.
	_, where := logs.Open(slog.LevelError)
	did("opened the log", where)

	// The entry in the applications menu.
	if runtime.GOOS == "linux" {
		if entry, err := desktop.Install("Assistant"); err == nil {
			did("wrote the menu entry", entry)
		}
	}

	// A whole brain, as the program starts it, and what it reads of other
	// programs' settings to offer a connection.
	root := t.TempDir()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	cfg := config.Default()
	cfg.OllamaURL = "http" + "://127.0.0.1:9"

	b := brain.New(db, cfg, root, filepath.Join(root, "brain.sqlite"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer b.Stop()

	b.ConnectPlans()
	b.MCPImports()

	did("started a brain and read other programs' settings", root)
}

// longAgo is when everything in the sentinel was last changed, as far as
// the file system says, before the helper runs.
var longAgo = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

/*
 * everythingUnder lists what is in a folder, each with when it last
 * changed. A folder's own time moves when something is made or removed
 * in it, so a file written and taken away again (how setup finds out
 * whether a place can be written) shows as well as one left behind.
 */
func everythingUnder(t *testing.T, dir string, stamp bool) []string {
	t.Helper()

	var out []string

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if stamp {
			if err := os.Chtimes(path, longAgo, longAgo); err != nil {
				return err
			}
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(dir, path)

		changed := "as it was"
		if !stamp && !info.ModTime().Equal(longAgo) {
			changed = "CHANGED"
		}

		out = append(out, rel+" "+changed)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

/*
 * The guard. A fresh test binary is started with every variable of the
 * account naming one sentinel folder, as `go test` starts each of them
 * with the real one. It does what the program does for anybody. Nothing
 * may appear in the sentinel, and nothing in it may change.
 *
 * On 08.12.2026 a run of the tests overwrote the file in which the owner's
 * computer remembers where his brain is, and until 14.12.2026 setup's tests
 * made and removed folders in his data folder and on his drives. This test
 * fails on the program as it was then.
 */
func TestATestRunLeavesTheAccountAsItWas(t *testing.T) {
	sentinel := t.TempDir()
	home := filepath.Join(sentinel, "home")

	// An account as a person has it: the folders are there, and one file
	// of the program's own that must stay as it is.
	kept := filepath.Join(home, ".config", paths.Name, "last-root.json")
	if runtime.GOOS == "windows" {
		kept = filepath.Join(home, "AppData", "Roaming", paths.Name, "last-root.json")
	} else if runtime.GOOS == "darwin" {
		kept = filepath.Join(home, "Library", "Application Support", paths.Name, "last-root.json")
	}

	for _, dir := range []string{
		filepath.Dir(kept),
		filepath.Join(home, ".local", "share"), filepath.Join(home, ".cache"), filepath.Join(home, ".local", "state"),
		filepath.Join(home, "AppData", "Local"), filepath.Join(sentinel, "run"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	const theirs = `{"path":"/where/the/owner/keeps/it","id":"1"}`

	if err := os.WriteFile(kept, []byte(theirs), 0o600); err != nil {
		t.Fatal(err)
	}

	before := everythingUnder(t, sentinel, true)

	var env []string

next:
	for _, kv := range os.Environ() {
		for _, name := range append([]string{mark}, theAccounts...) {
			if strings.HasPrefix(strings.ToUpper(kv), name+"=") {
				continue next
			}
		}

		env = append(env, kv)
	}

	env = append(env,
		helper+"=1",
		"HOME="+home, "USERPROFILE="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"), "XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
		"XDG_RUNTIME_DIR="+filepath.Join(sentinel, "run"),
		"APPDATA="+filepath.Join(home, "AppData", "Roaming"), "LOCALAPPDATA="+filepath.Join(home, "AppData", "Local"),
	)

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperDoesWhatTheProgramDoes$", "-test.v")
	cmd.Env = env

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the helper failed: %v\n%s", err, out)
	}

	// It really did the things: a guard that guards nothing passes too.
	if n := bytes.Count(out, []byte("DID ")); n < 9 {
		t.Fatalf("the helper did %d things, want at least 9:\n%s", n, out)
	}

	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "DID ") && strings.Contains(line, sentinel) {
			t.Errorf("done in the account the test binary was started with: %s", line)
		}
	}

	after := everythingUnder(t, sentinel, false)

	if strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Errorf("the account has changed.\nbefore:\n  %s\nafter:\n  %s\nthe helper said:\n%s",
			strings.Join(before, "\n  "), strings.Join(after, "\n  "), out)
	}

	if raw, err := os.ReadFile(kept); err != nil || string(raw) != theirs {
		t.Errorf("where the owner's brain is was overwritten: %q (%v)", raw, err)
	}
}
