package brain

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// bootTime is when this computer was switched on (btime in /proc/stat), or
// zero when it cannot be read. An automatic task late for a time before it
// says the computer was off.
func bootTime() time.Time {
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}
	}

	for _, line := range strings.Split(string(raw), "\n") {
		if rest, ok := strings.CutPrefix(line, "btime "); ok {
			if s, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 64); err == nil {
				return time.Unix(s, 0)
			}
		}
	}

	return time.Time{}
}
