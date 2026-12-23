package main

import (
	"strings"
	"testing"

	"pn-scripts-assistant/internal/preflight"
)

// The checker says memory it could not read in words: on Windows until
// 2.0.2 it printed "0GB RAM" and advised against a local model.
func TestTheCheckerSaysMemoryItCouldNotRead(t *testing.T) {
	line := machineLine(preflight.Hardware{CPUCores: 8, RAMUnread: true}, "no discrete GPU")
	if strings.Contains(line, "0GB") || !strings.Contains(line, "memory could not be read") {
		t.Errorf("unread memory is printed as %q", line)
	}

	if line := machineLine(preflight.Hardware{CPUCores: 8, RAMGB: 31}, "no discrete GPU"); !strings.Contains(line, "31GB RAM") {
		t.Errorf("31 GB read is printed as %q", line)
	}
}
