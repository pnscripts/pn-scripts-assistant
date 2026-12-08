//go:build !linux

package brain

import "time"

// bootTime is not read here: a late automatic task says the assistant was
// not running, or the computer slept, rather than that it was off.
func bootTime() time.Time { return time.Time{} }
