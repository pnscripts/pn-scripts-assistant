//go:build !unix

package inroot_test

type syscallStat struct{}

func sameDevice(a, b string, sa, sb *syscallStat) bool { return true }
