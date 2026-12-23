//go:build !linux && !darwin && !windows

package sysmem

// read has nobody to ask on this system.
func read() (total, available uint64, err error) {
	return 0, 0, ErrNoReader
}
