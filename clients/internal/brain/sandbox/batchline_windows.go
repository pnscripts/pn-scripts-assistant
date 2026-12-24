//go:build windows

package sandbox

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// throughCmd starts a batch file through the system's own cmd.exe with a
// line it reads as it is written (batchLine). Any other program is left as
// it is.
func throughCmd(cmd *exec.Cmd, name string, args []string) {
	if cmd.Err != nil {
		return
	}

	file := batchToStart(cmd.Path, name, cmd.Dir, lookPath)
	if file == "" {
		return
	}

	// The system's folder asked of the system, not of the environment.
	system, err := windows.GetSystemDirectory()
	if err != nil {
		cmd.Err = err

		return
	}

	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}

	cmd.Path = system + `\cmd.exe`
	cmd.SysProcAttr.CmdLine = batchLine(cmd.Path, file, args, syscall.EscapeArg)
}
