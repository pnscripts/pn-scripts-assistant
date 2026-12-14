//go:build unix && !linux

package ollamachild

import (
	"os/exec"
	"syscall"
)

type holder any

// prepare gives the child a process group of its own. There is no
// parent-death signal here; no release of the program installs Ollama on
// these systems.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func hold(*exec.Cmd) (holder, error) { return nil, nil }

func ask(cmd *exec.Cmd, _ holder) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
}

func end(cmd *exec.Cmd, _ holder) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

func sweep(cmd *exec.Cmd, _ holder) { end(cmd, nil) }
