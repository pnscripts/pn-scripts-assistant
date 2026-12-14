//go:build !linux && !windows

package finder

import (
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func cpuTime() time.Duration {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}

	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// LowPriority puts this process at the bottom for the processor.
func LowPriority() error { return unix.Setpriority(unix.PRIO_PROCESS, 0, 19) }
