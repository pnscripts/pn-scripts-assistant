package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * keepFinding gives the running program its journal and its watch (see
 * internal/brain/brain/finding.go): only the program that runs, never the
 * one-off commands, so one process writes the journal.
 *
 * What the journal holds from the last run that the brain does not (a
 * kill, a drive pulled out at the end) is written into the brain first.
 */
func keepFinding(b *brain.Brain, db *store.DB, root paths.Root, logger *slog.Logger, quit func()) {
	// Copies of brains a look was killed in the middle of.
	store.CleanLooks()

	if j, err := store.OpenJournal(journalPath(root)); err != nil {
		logger.Error("the journal on this computer could not be opened; what is said goes to the brain only", "error", err)
	} else {
		db.UseJournal(j)

		if rep, err := db.Replay(); err != nil {
			logger.Error("the journal could not be written into the brain", "error", err)
		} else if rep.Wrote() {
			logger.Info("wrote into the brain what an earlier run said and could not write",
				"conversations", rep.Conversations, "messages", rep.Messages, "renumbered", rep.Renumbered)
		}

		if _, err := db.Settle(); err != nil {
			logger.Warn("the journal was not settled", "error", err)
		}
	}

	if root.Chosen != "" {
		logger.Info("the brain was found by looking, not by the note", "root", root.Path, "how", root.Chosen)
	}

	b.Finding = brain.Finding{
		On:       true,
		ID:       root.ID,
		Borrowed: root.Borrowed,
		Sweep:    sweepInAProcess,
		Relaunch: func() error { return relaunch(quit) },
	}
}

// journalPath is the journal of one brain, in this computer's folder for
// the program: never on the brain's drive.
func journalPath(root paths.Root) string {
	id := root.ID
	if id == "" {
		// A brain whose marker has no id: named by its place, so two of
		// them never share a journal.
		sum := sha256.Sum256([]byte(filepath.Clean(root.Path)))
		id = "place-" + hex.EncodeToString(sum[:8])
	}

	return filepath.Join(paths.MachineFolder(), "journal", id+".journal")
}

/*
 * sweepInAProcess runs the daily look as `find-sweep`, a process of this
 * program at the lowest priority, and waits for it. Ending ctx ends it
 * where it is; it goes on from there next time.
 */
func sweepInAProcess(ctx context.Context) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, self, "find-sweep")
	cmd.Stdout, cmd.Stderr = nil, nil

	return cmd.Run()
}

// runFindSweep is the daily look's own process (not for people).
func runFindSweep(_ []string) error {
	if err := finder.LowPriority(); err != nil {
		fmt.Fprintf(os.Stderr, "find-sweep: could not lower its own priority: %v\n", err)
	}

	rep := finder.SweepNow(context.Background(), nil, finder.Budget{}, nil)

	return json.NewEncoder(os.Stdout).Encode(rep)
}

/*
 * relaunch starts the program again on the brain the note names, once
 * this one has ended (it holds the one-copy lock until then), and ends
 * this one the way its own Quit does.
 */
func relaunch(quit func()) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}

	args := append([]string{"relaunch-after", strconv.Itoa(os.Getpid())}, os.Args[1:]...)

	cmd := exec.Command(self, args...)
	detach(cmd)

	if err := cmd.Start(); err != nil {
		return err
	}

	go func() { _ = cmd.Wait() }()

	quit()

	return nil
}

// runRelaunchAfter waits for a process to end, then starts the program
// with the arguments given (not for people).
func runRelaunchAfter(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("relaunch-after needs a process number")
	}

	pid, err := strconv.Atoi(args[0])
	if err != nil {
		return err
	}

	deadline := time.Now().Add(2 * time.Minute)
	for alive(pid) && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}

	if alive(pid) {
		return fmt.Errorf("process %d did not end", pid)
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	cmd := exec.Command(self, args[1:]...)
	detach(cmd)

	return cmd.Start()
}
