package machine

import (
	"runtime"
	"testing"
)

// The running program chooses and judges models by the computer's memory
// (models.WhatItCanRun reads it here). Off Linux it read none, so on Windows
// Settings said "0 GB of memory" and every model was "larger than this
// machine's memory", whatever the computer had.
func TestTheRunningProgramKnowsThisComputersMemory(t *testing.T) {
	load := Current()

	if load.MemoryTotalBytes < 1<<30 {
		t.Fatalf("the memory of this computer is reported as %d bytes", load.MemoryTotalBytes)
	}

	// macOS says how much there is and not, in one number, how much is in
	// use: that stays unknown there.
	if runtime.GOOS == "darwin" {
		return
	}

	if load.MemoryUsedBytes == 0 || load.MemoryUsedBytes >= load.MemoryTotalBytes {
		t.Errorf("%d bytes of %d are reported in use", load.MemoryUsedBytes, load.MemoryTotalBytes)
	}
}

// A system that says only how much memory there is has no percent in use:
// the dial shows unknown, not 0 %.
func TestMemoryInUseThatIsNotReportedIsNotNought(t *testing.T) {
	if got := (Load{MemoryTotalBytes: 32 << 30}).MemoryPercent(); got != -1 {
		t.Errorf("memory with no figure for its use is %v %% in use, want -1", got)
	}

	if got := (Load{MemoryTotalBytes: 32 << 30, MemoryUsedBytes: 8 << 30}).MemoryPercent(); got != 25 {
		t.Errorf("8 of 32 GB is %v %%, want 25", got)
	}
}
