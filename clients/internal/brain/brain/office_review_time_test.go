package brain

import "time"

// time5 is a wait no step of a test should need.
func time5() <-chan time.Time { return time.After(5 * time.Second) }
