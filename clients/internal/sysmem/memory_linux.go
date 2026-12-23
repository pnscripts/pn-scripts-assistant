package sysmem

import "os"

// read is what Linux reports in /proc/meminfo.
func read() (total, available uint64, err error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, err
	}

	return InMeminfo(string(data))
}
