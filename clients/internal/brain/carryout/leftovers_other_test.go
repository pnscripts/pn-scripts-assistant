//go:build !linux

package carryout

import "testing"

// nothingOutlives: see the Linux file. Nothing is carried out on this
// system yet, so nothing a test starts here can be left behind.
func nothingOutlives(*testing.T, string) {}
