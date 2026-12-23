package machine

import "testing"

// The running program chooses and judges models by the computer's memory
// (models.WhatItCanRun reads it here). Off Linux it read none, so on Windows
// Settings said "0 GB of memory" and every model was "larger than this
// machine's memory", whatever the computer had.
func TestTheRunningProgramKnowsThisComputersMemory(t *testing.T) {
	load := Current()

	if load.MemoryTotalBytes < 1<<30 {
		t.Fatalf("the memory of this computer is reported as %d bytes", load.MemoryTotalBytes)
	}

	if load.MemoryUsedBytes == 0 || load.MemoryUsedBytes >= load.MemoryTotalBytes {
		t.Errorf("%d bytes of %d are reported in use", load.MemoryUsedBytes, load.MemoryTotalBytes)
	}
}
