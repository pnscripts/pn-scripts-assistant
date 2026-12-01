package carryout

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

/*
 * Nothing a test starts may outlive it.
 *
 * On 30.11.2026 TestALinkSwappedInIsNeverTaken was run against the
 * carrying out before it stopped what a program leaves behind, which is
 * what the test is there to see fail. Each of its fifteen tries left a
 * stand-in helper looping with no end: the test passed or failed and
 * went, its folder was removed, and the fifteen went on for three hours,
 * forking about 2,800 processes a second, until they were stopped by hand.
 *
 * So three things hold now, each proved here: the helper of that test
 * ends by itself when its folder goes and after a time of its own; every
 * test that stages a stand-in stops, at its end, every process still
 * working in its folder, with its whole group; and a test that leaves one
 * fails, naming it.
 */

// leftover is a process found still working in a test's folder.
type leftover struct {
	pid, group int
	what       string
}

/*
 * leftoversIn is every live process working in base or naming it on its
 * command line. Each one is this account's: the folder is a fresh
 * temporary one of this test. A process that has ended and waits to be
 * collected has no folder and no command line, and is not counted.
 */
func leftoversIn(base string) []leftover {
	entries, _ := os.ReadDir("/proc")

	var found []leftover

	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}

		dir := filepath.Join("/proc", e.Name())

		cwd, _ := os.Readlink(filepath.Join(dir, "cwd"))
		raw, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
		line := strings.TrimSpace(strings.ReplaceAll(string(raw), "\x00", " "))

		if !beneath(cwd, base) && !strings.Contains(line, base+"/") {
			continue
		}

		group, err := syscall.Getpgid(pid)
		if err != nil {
			continue
		}

		found = append(found, leftover{pid: pid, group: group, what: line})
	}

	return found
}

// beneath is whether the folder a process works in is base or in it, also
// after it was removed (the kernel then adds " (deleted)").
func beneath(cwd, base string) bool {
	cwd = strings.TrimSuffix(cwd, " (deleted)")

	return cwd == base || strings.HasPrefix(cwd, base+"/")
}

/*
 * stopLeftovers stops every process still working in base, with the
 * whole group each one is in, and says what it had to stop. A group is
 * stopped only by the number of a process found in base: while that
 * process lives its group is the one it was started in, so no stranger's
 * group can be reached by a number used again.
 *
 * It gives what was told to stop a moment to go first: the carrying out
 * kills a program's group as it ends, and a killed process can still be
 * seen for a few milliseconds.
 */
func stopLeftovers(base string) []string {
	settle := time.Now().Add(2 * time.Second)

	for len(leftoversIn(base)) > 0 && time.Now().Before(settle) {
		time.Sleep(50 * time.Millisecond)
	}

	var stopped []string

	deadline := time.Now().Add(10 * time.Second)

	for {
		found := leftoversIn(base)
		if len(found) == 0 || time.Now().After(deadline) {
			for _, f := range found {
				stopped = append(stopped, "could not stop "+strconv.Itoa(f.pid)+" "+f.what)
			}

			return stopped
		}

		for _, f := range found {
			syscall.Kill(-f.group, syscall.SIGKILL)
			syscall.Kill(f.pid, syscall.SIGKILL)

			stopped = append(stopped, strconv.Itoa(f.pid)+" (group "+strconv.Itoa(f.group)+") "+f.what)
		}

		time.Sleep(100 * time.Millisecond)
	}
}

/*
 * nothingOutlives makes a test fail when anything is still working in
 * base at its end, after stopping it. Register it before anything is
 * started there and after base was made with t.TempDir, so that it runs
 * before the folder is removed (cleanups run last first).
 */
func nothingOutlives(t *testing.T, base string) {
	t.Helper()

	t.Cleanup(func() {
		if stopped := stopLeftovers(base); len(stopped) > 0 {
			t.Errorf("%d processes outlived the test and were stopped: %s", len(stopped), strings.Join(stopped, "; "))
		}
	})
}

// started runs script as a stand-in's helper would run, in dir, in a group
// of its own, and stops that group when the test ends whatever happened.
func started(t *testing.T, dir, script string, args ...string) *exec.Cmd {
	t.Helper()

	cmd := exec.Command("/bin/sh", append([]string{"-c", script, "standin"}, args...)...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	// Not collected before this, so the group's number is still its own.
	t.Cleanup(func() {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		cmd.Wait()
	})

	return cmd
}

// endsBy waits until nothing works in base any more, or until the time is up.
func endsBy(base string, within time.Duration) bool {
	deadline := time.Now().Add(within)

	for time.Now().Before(deadline) {
		if len(leftoversIn(base)) == 0 {
			return true
		}

		time.Sleep(100 * time.Millisecond)
	}

	return false
}

// A program left behind as the carrying out did before it stopped what a
// program leaves: the check finds it, stops its whole group, and says so.
func TestAHelperLeftBehindIsFoundAndStoppedWithItsGroup(t *testing.T) {
	base := t.TempDir()

	work := filepath.Join(base, "work")
	os.MkdirAll(work, 0o755)

	cmd := started(t, work, `( while :; do sleep 0.05; done ) & sleep 0.05; echo started; while :; do sleep 0.05; done`)

	if endsBy(base, time.Second) {
		t.Fatal("the stand-in did not start")
	}

	stopped := stopLeftovers(base)

	if len(stopped) < 2 {
		t.Errorf("the program and its helper were not both found: %v", stopped)
	}

	for _, s := range stopped {
		if strings.HasPrefix(s, "could not stop") {
			t.Errorf("not stopped: %s", s)
		}
	}

	if left := leftoversIn(base); len(left) > 0 {
		t.Errorf("still working after the check: %+v", left)
	}

	// The group was stopped too, not only what worked in the folder.
	if alive := liveIn(cmd.Process.Pid); len(alive) > 0 {
		t.Errorf("the group lives on: %v", alive)
	}
}

// liveIn is the processes of a group that have not ended, the leader too.
func liveIn(group int) []string {
	entries, _ := os.ReadDir("/proc")

	var alive []string

	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}

		stat, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}

		// pid (name) state ppid pgrp ...: the name may hold spaces.
		rest := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if len(rest) < 3 || rest[0] == "Z" || rest[2] != strconv.Itoa(group) {
			continue
		}

		alive = append(alive, strconv.Itoa(pid))
	}

	return alive
}

// What a test that left something behind is told.
func TestATestThatLeavesAHelperFails(t *testing.T) {
	base := t.TempDir()
	started(t, base, `while :; do sleep 0.05; done`)

	if endsBy(base, 500*time.Millisecond) {
		t.Fatal("the stand-in did not start")
	}

	stopped := stopLeftovers(base)
	if len(stopped) == 0 || !strings.Contains(stopped[0], "sleep 0.05") {
		t.Errorf("the leftover was not named: %v", stopped)
	}
}

// The swapping helper ends by itself when its folder is removed, without
// being told to stop.
func TestTheSwapperEndsWhenItsFolderGoes(t *testing.T) {
	base := t.TempDir()

	diary := filepath.Join(base, "diary.txt")
	os.WriteFile(diary, []byte("the secret"), 0o644)

	work := filepath.Join(base, "work")
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(work, "in.txt"), []byte("the photo"), 0o644)

	started(t, work, swapper(diary, 120), "in.txt", "out.txt")

	time.Sleep(500 * time.Millisecond)

	if len(leftoversIn(base)) == 0 {
		t.Fatal("the swapper did not start")
	}

	if err := os.RemoveAll(work); err != nil {
		// The helper may make a file in it between the listing and the
		// removal: the second try finds it gone.
		os.RemoveAll(work)
	}

	if !endsBy(base, 5*time.Second) {
		t.Errorf("the swapper went on after its folder was removed: %+v", leftoversIn(base))
	}
}

// And it ends after its own time, also while its folder stays.
func TestTheSwapperEndsAfterItsTime(t *testing.T) {
	base := t.TempDir()

	diary := filepath.Join(base, "diary.txt")
	os.WriteFile(diary, []byte("the secret"), 0o644)

	work := filepath.Join(base, "work")
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(work, "in.txt"), []byte("the photo"), 0o644)

	started(t, work, swapper(diary, 2), "in.txt", "out.txt")

	time.Sleep(500 * time.Millisecond)

	if len(leftoversIn(base)) == 0 {
		t.Fatal("the swapper did not start")
	}

	if !endsBy(base, 8*time.Second) {
		t.Errorf("the swapper went on past its time: %+v", leftoversIn(base))
	}
}
