//go:build !linux && !darwin && !windows

package preflight

// totalMemory has nobody to ask on this system.
func totalMemory() (uint64, error) {
	return 0, errNoMemoryReader
}
