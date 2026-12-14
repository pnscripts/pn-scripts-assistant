//go:build windows

package finder

import (
	"time"

	"golang.org/x/sys/windows"
)

func cpuTime() time.Duration {
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(windows.CurrentProcess(), &c, &e, &k, &u) != nil {
		return 0
	}

	return time.Duration((int64(k.HighDateTime)<<32|int64(k.LowDateTime))+(int64(u.HighDateTime)<<32|int64(u.LowDateTime))) * 100
}

// LowPriority puts this process at the bottom for the processor and, in
// background mode, for the disk.
func LowPriority() error {
	const processModeBackgroundBegin = 0x00100000

	// Background mode on its own (it lowers the disk and memory priority
	// too), then the idle class.
	_ = windows.SetPriorityClass(windows.CurrentProcess(), processModeBackgroundBegin)

	return windows.SetPriorityClass(windows.CurrentProcess(), windows.IDLE_PRIORITY_CLASS)
}
