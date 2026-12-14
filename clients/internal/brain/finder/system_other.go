//go:build !linux

package finder

import (
	"context"
	"time"
)

// Elsewhere than Linux the watch has no events: what the index names is
// looked at again every half hour (Refresh), and the daily look finds the
// rest. Battery and load are not read; the look keeps its budget.

func onBattery() bool  { return false }
func loadIsHigh() bool { return false }
func bytesRead() int64 { return 0 }

// watchMounts looks at the places drives appear every half minute.
func watchMounts(ctx context.Context, changed chan<- string) {
	last := map[string]bool{}
	for _, d := range Drives() {
		last[d] = true
	}

	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}

		now := map[string]bool{}

		for _, d := range Drives() {
			now[d] = true

			if !last[d] {
				select {
				case changed <- d:
				default:
				}
			}
		}

		last = now
	}
}

func watchFolders(ctx context.Context, _ func() []string, _ chan<- string) { <-ctx.Done() }
