//go:build !unix && !windows

package ollamachild

import "os/exec"

type holder any

func prepare(*exec.Cmd) {}

func hold(*exec.Cmd) (holder, error) { return nil, nil }

func ask(cmd *exec.Cmd, _ holder) { end(cmd, nil) }

func end(cmd *exec.Cmd, _ holder) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func sweep(*exec.Cmd, holder) {}
