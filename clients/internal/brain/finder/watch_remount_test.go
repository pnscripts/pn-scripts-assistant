//go:build linux

package finder

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

/*
 * Soak 12h-3, 15.12.2026 (14:31 and 20:33): the stick was pulled out and
 * put back while the program ran, and a few minutes later the brain was
 * moved off it to the home folder (copied, then deleted on the stick).
 * The program never followed it: the folders it watched were still the
 * ones on the stick as it was before it was pulled out (a drive taken
 * away while a file on it is open stays alive, out of sight, until that
 * file is closed), so the delete on the stick that came back was never
 * told, and nothing else looks. Every other move in the run was followed
 * at the first look after the person stopped talking (182 to 210 s).
 *
 * Here with a real mount (a user namespace of its own, no root), both
 * ways the old drive ends: let go of at once when the brain reopens on
 * the stick that came back, or held a while longer.
 */
func TestAFolderOnAStickPutBackIsWatchedAgain(t *testing.T) {
	for _, held := range []string{"let go", "held"} {
		t.Run(held, func(t *testing.T) {
			if os.Getenv("FINDER_IN_NAMESPACE") == "remount-"+held {
				watchedAfterRemount(t, held == "held")

				return
			}

			unshare, err := exec.LookPath("unshare")
			if err != nil {
				t.Skip("no unshare here")
			}

			cmd := exec.Command(unshare, "-Urm", "--propagation", "private", os.Args[0],
				"-test.run=^TestAFolderOnAStickPutBackIsWatchedAgain$/^"+map[bool]string{true: "held", false: "let_go"}[held == "held"]+"$", "-test.v")
			cmd.Env = append(os.Environ(), "FINDER_IN_NAMESPACE=remount-"+held, "FINDER_DRIVES="+t.TempDir())

			out, err := cmd.CombinedOutput()
			if err != nil {
				if probe := exec.Command(unshare, "-Urm", "true"); probe.Run() != nil {
					t.Skipf("user namespaces are not allowed here: %s", out)
				}

				t.Fatalf("in the namespace: %v\n%s", err, out)
			}

			t.Logf("%s", out)
		})
	}
}

func watchedAfterRemount(t *testing.T, held bool) {
	base := os.Getenv("FINDER_DRIVES")
	t.Setenv("PN_SCRIPTS_ASSISTANT_DRIVES", base)
	stick := filepath.Join(base, "STICK")
	brain := filepath.Join(stick, "Brain")

	mount := func() {
		t.Helper()

		if out, err := exec.Command("mount", "-t", "tmpfs", "-o", "size=1m", "teststick", stick).CombinedOutput(); err != nil {
			t.Fatalf("mount: %v %s", err, out)
		}

		if err := os.MkdirAll(brain, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.MkdirAll(stick, 0o700); err != nil {
		t.Fatal(err)
	}

	mount()

	// The brain's database, open as the program keeps it.
	open, err := os.Create(filepath.Join(brain, Database))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	changed := make(chan string, 64)

	go watchFolders(ctx, func() []string { return []string{brain, stick} }, changed)

	time.Sleep(300 * time.Millisecond)

	// Pulled out (the file still open keeps the old drive alive), put
	// back, the brain copied back onto it.
	if out, err := exec.Command("umount", "-l", stick).CombinedOutput(); err != nil {
		t.Fatalf("umount: %v %s", err, out)
	}

	mount()

	defer exec.Command("umount", "-l", stick).Run()

	if !held {
		// Reopened on the stick that came back: the old drive let go.
		open.Close()
	} else {
		defer open.Close()
	}

	// What the plugging told is looked at; the watch settles: two looks
	// at the folders, so the second has seen the stick put back even on a
	// slow computer (review 25b.N4).
	time.Sleep(3*folderLookEvery + time.Second)

	for len(changed) > 0 {
		<-changed
	}

	// Moved off the stick by a person: copied elsewhere, then deleted.
	if err := os.RemoveAll(brain); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(15 * time.Second)

	for {
		select {
		case got := <-changed:
			if got == brain || got == stick {
				return
			}
		case <-deadline:
			t.Fatalf("the brain's folder deleted on the stick that came back was not told (the old drive %s)",
				map[bool]string{true: "held", false: "let go"}[held])
		}
	}
}
