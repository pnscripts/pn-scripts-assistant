//go:build unix

package inroot_test

import "syscall"

type syscallStat = syscall.Stat_t

func sameDevice(a, b string, sa, sb *syscallStat) bool {
	if syscall.Stat(a, sa) != nil || syscall.Stat(b, sb) != nil {
		return true
	}

	return sa.Dev == sb.Dev
}
