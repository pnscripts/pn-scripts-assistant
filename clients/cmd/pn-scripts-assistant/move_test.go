package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/server"
	"pn-scripts-assistant/internal/brain/storage"
)

func moveHome(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("APPDATA", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, ".local", "share"))
	t.Setenv("PN_SCRIPTS_ASSISTANT_DATA_ROOT", "")
	t.Setenv("PN_SCRIPTS_ASSISTANT_SEARCH_PATHS", "")
	t.Setenv("PN_SCRIPTS_ASSISTANT_DRIVES", "none")

	// The test's folders stand for a person's (they are under the
	// system's temporary folder, where a brain is never believed).
	was := finder.TemporaryBases
	finder.TemporaryBases = func() []string { return []string{"/nowhere-temporary"} }
	t.Cleanup(func() { finder.TemporaryBases = was })

	return home
}

/*
 * `move` said it refuses while the brain is serving, and did not check:
 * a database being written was copied and the original removed. Now the
 * lock the serving program holds refuses it and nothing is copied; and a
 * move done is noted where it went, so the next start opens it there.
 */
func TestMoveIsRefusedWhileTheAssistantRunsAndNotedWhereItWent(t *testing.T) {
	home := moveHome(t)

	dir := filepath.Join(home, "Brain")

	r, err := paths.Create(dir)
	if err != nil {
		t.Fatal(err)
	}

	paths.Remember(r)

	lock, err := server.Claim(dir)
	if err != nil {
		t.Fatal(err)
	}

	to := filepath.Join(home, "Elsewhere")

	err = runMove([]string{to})
	if err == nil || !strings.Contains(err.Error(), "running on this brain") {
		t.Errorf("moved while running: %v", err)
	}

	if _, serr := os.Stat(to); serr == nil {
		t.Error("something was copied while the brain was running")
	}

	lock.Release()

	if err := runMove([]string{to}); err != nil {
		t.Fatalf("closed, the move: %v", err)
	}

	if _, err := os.Stat(filepath.Join(to, server.LockName)); err == nil {
		t.Error("the running lock was carried along")
	}

	got, err := paths.Find()
	if err != nil || got.Path != to || got.ID != r.ID {
		t.Errorf("the next start: %q %q %v, want %s", got.Path, got.ID, err, to)
	}
}

// Review 17.3: a brain named for this run is not moved (nothing would
// find it again), and the command says what to do.
func TestMoveRefusesABrainNamedForThisRun(t *testing.T) {
	home := moveHome(t)

	dir := filepath.Join(home, "Brain")
	if _, err := paths.Create(dir); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PN_SCRIPTS_ASSISTANT_DATA_ROOT", dir)

	err := runMove([]string{filepath.Join(home, "Elsewhere")})
	if err == nil || !strings.Contains(err.Error(), "PN_SCRIPTS_ASSISTANT_DATA_ROOT") {
		t.Errorf("a borrowed brain: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, paths.Marker)); err != nil {
		t.Errorf("the brain left its place: %v", err)
	}
}

func TestTheMovesLockNameIsTheServersOwn(t *testing.T) {
	if storage.RunningLock != server.LockName {
		t.Errorf("storage.RunningLock %q, server.LockName %q", storage.RunningLock, server.LockName)
	}
}
