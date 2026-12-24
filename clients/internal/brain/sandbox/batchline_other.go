//go:build !windows

package sandbox

import "os/exec"

// throughCmd is for Windows alone: elsewhere a file called run.cmd is a file
// like any other.
func throughCmd(*exec.Cmd, string, []string) {}
