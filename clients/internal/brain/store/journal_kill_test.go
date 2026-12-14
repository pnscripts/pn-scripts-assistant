//go:build !windows

package store

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * Killed at every step of writing (kill -9: no deferred function, no
 * flush): after a start, every message whose journal line reached the
 * disk is in the brain exactly once, nothing else is, and the database is
 * whole.
 */
func TestKilledAtEveryStepNothingIsLostOrWrittenTwice(t *testing.T) {
	if os.Getenv("PN_JOURNAL_KILL_AT") != "" {
		killedChild()

		return
	}

	steps := []string{"journal-write", "journal-sync", "brain-write"}

	for n := 1; n <= 9; n++ {
		for _, step := range steps {
			t.Run(fmt.Sprintf("%s-%d", step, n), func(t *testing.T) {
				dir := filepath.Join(t.TempDir(), "brain")
				key := mustKey(t)

				keyFile := filepath.Join(t.TempDir(), "key")
				os.WriteFile(keyFile, key.Raw(), 0o600)

				cmd := exec.Command(os.Args[0], "-test.run=^TestKilledAtEveryStepNothingIsLostOrWrittenTwice$")
				cmd.Env = append(os.Environ(), "PN_JOURNAL_KILL_AT="+step+":"+strconv.Itoa(n), "PN_JOURNAL_DIR="+dir, "PN_JOURNAL_KEY="+keyFile)

				out, err := cmd.CombinedOutput()

				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
					t.Fatalf("the child was not killed: %v\n%s", err, out)
				}

				db, err := OpenSealed(filepath.Join(dir, "brain.sqlite"), key)
				if err != nil {
					t.Fatalf("the brain does not open after the kill: %v", err)
				}
				defer db.Close()

				j, err := OpenJournal(filepath.Join(dir+"-journal", "brain.journal"))
				if err != nil {
					t.Fatal(err)
				}
				defer j.Close()

				db.UseJournal(j)

				if _, err := db.Replay(); err != nil {
					t.Fatal(err)
				}

				var ok string
				db.SQL().QueryRow(`PRAGMA integrity_check`).Scan(&ok)

				if ok != "ok" {
					t.Fatalf("the database is not whole: %s", ok)
				}

				got := said(t, db)

				// What the child got to: each message is one write, one sync,
				// one brain write, in that order (the conversation first).
				seen := map[string]int{}
				for _, g := range got {
					seen[g]++
					if seen[g] > 1 {
						t.Errorf("written twice: %q", g)
					}
				}

				// The messages are a run from the first, with none missing in
				// the middle.
				for i := range got {
					if got[i] != fmt.Sprintf("K: user: message %02d", i) {
						t.Errorf("message %d is %q", i, got[i])
					}
				}

				/*
				 * Which item was being written when the kill came (0 is the
				 * conversation): each writes a line, flushes it, writes the
				 * brain, then writes its number (a second line, unflushed).
				 * Every item before it was finished, so its message must be
				 * there; the one being written may be there; none after.
				 */
				item := n - 1
				if step == "journal-write" {
					item = (n - 1) / 2
				}

				least, most := item-1, item
				if least < 0 {
					least = 0
				}

				if len(got) < least || len(got) > most {
					t.Errorf("killed at %s #%d (item %d): %d messages kept, want %d to %d: %q", step, n, item, len(got), least, most, got)
				}
			})
		}
	}
}

// killedChild writes a conversation and messages, and is killed at the
// step named.
func killedChild() {
	at := strings.SplitN(os.Getenv("PN_JOURNAL_KILL_AT"), ":", 2)
	n, _ := strconv.Atoi(at[1])
	dir := os.Getenv("PN_JOURNAL_DIR")

	raw, _ := os.ReadFile(os.Getenv("PN_JOURNAL_KEY"))
	key, _ := vault.NewKey(raw)

	db, err := OpenSealed(filepath.Join(dir, "brain.sqlite"), key)
	if err != nil {
		panic(err)
	}

	j, err := OpenJournal(filepath.Join(dir+"-journal", "brain.journal"))
	if err != nil {
		panic(err)
	}

	db.UseJournal(j)

	count := 0

	j.Fault(func(step string) error {
		if step == at[0] {
			count++
			if count == n {
				syscall.Kill(os.Getpid(), syscall.SIGKILL)
				select {}
			}
		}

		return nil
	})

	conv, _ := db.NewConversation("K")

	for i := 0; i < 20; i++ {
		db.AddMessage(conv, "user", "", "", fmt.Sprintf("message %02d", i))
	}

	os.Exit(0)
}
