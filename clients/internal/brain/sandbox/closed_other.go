//go:build !linux

package sandbox

import "os/exec"

// CanClose is whether a program can be started closed in. Only Linux has
// the means this package uses.
func CanClose() bool { return false }

// CanOwnTmp is whether a closed program can be given a temporary folder of
// its own.
func CanOwnTmp() bool { return false }

func ownPlace(*exec.Cmd) {}
