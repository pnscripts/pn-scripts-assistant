//go:build linux && !amd64 && !arm64

package sandbox

// No filter is written for this processor: CanClose is false.
const (
	auditArch = 0
	otherABI  = 0xffff_ffff
)

var byName []uint32
