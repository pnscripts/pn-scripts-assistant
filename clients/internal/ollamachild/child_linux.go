package ollamachild

import (
	"os/exec"
	"syscall"
)

// holder is what keeps the child's processes together; on Linux the
// process group, which needs nothing held.
type holder any

/*
 * prepare gives the child a process group of its own, so that it and the
 * runners it starts can be ended together, and asks the kernel to end it
 * when the thread that started it is gone: a killed assistant leaves no
 * Ollama behind.
 */
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
}

func hold(*exec.Cmd) (holder, error) { return nil, nil }

// ask asks the child, and what it started, to end.
func ask(cmd *exec.Cmd, _ holder) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
}

// end ends them without asking.
func end(cmd *exec.Cmd, _ holder) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// sweep ends whatever of the group is left after the child itself is gone.
func sweep(cmd *exec.Cmd, _ holder) { end(cmd, nil) }
