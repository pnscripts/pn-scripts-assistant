//go:build linux

package main

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

/*
 * Found by the soak: the program is ended to be started again on a moved
 * brain, and the new one waits for the old to end. A process that has
 * ended but whose parent has not yet collected it (a launcher that never
 * waits, the soak's own driver) is still answered for by kill(pid, 0), so
 * the new one waited its full two minutes and the brain was not open
 * anywhere meanwhile. An ended process is not alive, collected or not.
 */
func TestAnEndedProcessIsNotAlive(t *testing.T) {
	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	pid := cmd.Process.Pid

	// Not collected: it stays in the table, ended, until Wait.
	deadline := time.Now().Add(10 * time.Second)
	for alive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}

	if alive(pid) {
		t.Error("a process that has ended and is not yet collected counts as alive")
	}

	_ = cmd.Wait()

	if !alive(cmdSelf()) {
		t.Error("a running process counts as not alive")
	}
}

func cmdSelf() int { return os.Getpid() }
