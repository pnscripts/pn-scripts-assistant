package preflight

import "os"

// totalMemory is the memory Linux reports, in bytes.
func totalMemory() (uint64, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}

	return memoryInMeminfo(string(data))
}
