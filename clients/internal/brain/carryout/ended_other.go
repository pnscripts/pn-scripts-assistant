//go:build !linux

package carryout

import (
	"io/fs"
	"os"
	"os/exec"

	"pn-scripts-assistant/internal/brain/sandbox"
)

// ended: see the Linux file. Nothing is carried out on this system yet
// (no program can be shut in here), so this is never reached.
func ended(cmd *exec.Cmd) error {
	err := cmd.Run()

	if cmd.Process != nil {
		sandbox.KillGroup(cmd.Process.Pid)
	}

	return err
}

func written(info fs.FileInfo) int64 { return info.Size() }

func room(string) int64 { return 0 }

func dataFrom(f *os.File, at, size int64) (data, hole int64) { return at, size }
