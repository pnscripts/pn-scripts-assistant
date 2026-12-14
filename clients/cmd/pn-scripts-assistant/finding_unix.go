//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// detach starts cmd in a session of its own, so it outlives this process.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// alive reports whether a process with this number is running: an
// ended one its parent has not collected yet (a zombie) is not.
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	if err != nil && err != syscall.EPERM {
		return false
	}

	return !ended(pid)
}

/*
 * ended reports whether the process has ended and waits only to be
 * collected: state Z or X in /proc/<pid>/stat, after the name (which is in
 * brackets and may hold spaces or brackets itself). Where there is no
 * /proc (macOS, BSD) it cannot be told, and the process counts as running.
 */
func ended(pid int) bool {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}

	s := string(raw)

	i := strings.LastIndexByte(s, ')')
	if i < 0 || i+2 >= len(s) {
		return false
	}

	return s[i+2] == 'Z' || s[i+2] == 'X'
}
