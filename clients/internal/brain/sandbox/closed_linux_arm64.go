package sandbox

import "golang.org/x/sys/unix"

// auditArch is how the kernel names this processor's own system calls.
// No second way of calling shares the name here, so no number is so high.
const (
	auditArch = unix.AUDIT_ARCH_AARCH64
	otherABI  = 0xffff_ffff
)

// byName: see the amd64 file. This processor never had the older calls.
var byName = []uint32{
	unix.SYS_FCHMODAT, unix.SYS_FCHMODAT2, unix.SYS_FCHOWNAT,
	unix.SYS_SETXATTR, unix.SYS_LSETXATTR, unix.SYS_REMOVEXATTR, unix.SYS_LREMOVEXATTR,
	unix.SYS_SETXATTRAT, unix.SYS_REMOVEXATTRAT, unix.SYS_FILE_SETATTR,
	unix.SYS_FCHMOD, unix.SYS_FCHOWN, unix.SYS_FSETXATTR, unix.SYS_FREMOVEXATTR, unix.SYS_UTIMENSAT,
}
