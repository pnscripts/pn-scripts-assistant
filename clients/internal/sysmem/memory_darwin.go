package sysmem

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
)

// read is the memory macOS reports. How much is available it does not say
// in one number, so that is left 0.
func read() (total, available uint64, err error) {
	out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0, 0, err
	}

	bytes, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return 0, 0, err
	}

	if bytes == 0 {
		return 0, 0, errors.New("hw.memsize is 0")
	}

	return bytes, 0, nil
}
