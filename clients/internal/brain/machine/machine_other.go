//go:build !linux

package machine

import (
	"runtime"

	"pn-scripts-assistant/internal/sysmem"
)

// current reports the memory, where the system says it, and leaves the rest
// unknown.
//
// The running program judges and orders models by the memory
// (models.WhatItCanRun). Until 2.0.2 it had none off Linux, so on Windows
// Settings said "0 GB of memory" and every model was "larger than this
// machine's memory". Windows says the total and what is available in one
// call; macOS the total.
//
// Processor and graphics card use are left unknown rather than approximated,
// and Available stays false: there is no machine of these kinds in this
// project's development environment, so the figures of the Operations view
// would be written blind, and a figure written blind is exactly the sort of
// thing this interface refuses to display.
func current() Load {
	load := Load{
		CPUPercent: -1,
		GPUPercent: -1,
		Cores:      runtime.NumCPU(),
		Available:  false,
	}

	total, available, err := sysmem.Read()
	if err != nil {
		return load
	}

	load.MemoryTotalBytes = total
	if available > 0 && available <= total {
		load.MemoryUsedBytes = total - available
	}

	return load
}
