// Package sysmem reads how much memory the computer has from the system it
// runs on.
//
// Setup chooses a model by it and the running program judges models by it.
// Until 2.0.2 each read it for itself, and only on Linux (setup on macOS
// too): on Windows both worked with 0. One reader, so a system is either
// read by both or by neither.
package sysmem

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrNoReader is what a system the program cannot ask answers with.
var ErrNoReader = errors.New("this system is not one the program can ask for its memory")

// Read is the physical memory in bytes: all of it, and how much of it a
// program could still get. Available is 0 where the system does not say.
// An error means the total is not known, and 0 then means nothing.
func Read() (total, available uint64, err error) {
	return read()
}

// InMeminfo is MemTotal and MemAvailable of /proc/meminfo, in bytes.
func InMeminfo(text string) (total, available uint64, err error) {
	var found bool

	for _, line := range strings.Split(text, "\n") {
		name, rest, ok := strings.Cut(line, ":")
		if !ok || (name != "MemTotal" && name != "MemAvailable") {
			continue
		}

		fields := strings.Fields(rest)
		if len(fields) < 1 {
			if name == "MemTotal" {
				return 0, 0, errors.New("MemTotal has no number")
			}

			continue
		}

		kb, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			if name == "MemTotal" {
				return 0, 0, fmt.Errorf("MemTotal: %w", err)
			}

			continue
		}

		if name == "MemTotal" {
			total, found = kb*1024, true
		} else {
			available = kb * 1024
		}
	}

	if !found {
		return 0, 0, errors.New("no MemTotal line")
	}

	if total == 0 {
		return 0, 0, errors.New("MemTotal is 0")
	}

	return total, available, nil
}
