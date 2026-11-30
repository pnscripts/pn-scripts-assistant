package sandbox

import "golang.org/x/sys/unix"

// auditArch is how the kernel names this processor's own system calls;
// otherABI is where the numbers of another way of calling begin (x32).
const (
	auditArch = unix.AUDIT_ARCH_X86_64
	otherABI  = 0x4000_0000
)

/*
 * byName is the system calls that change something about a file which
 * Landlock does not hold: permissions, owner, labels, dates. By the
 * file's name, and through an open file too: a file handed over to be
 * read can be opened to read, and its owner may change all of these
 * through that opening.
 */
var byName = []uint32{
	unix.SYS_CHMOD, unix.SYS_FCHMODAT, unix.SYS_FCHMODAT2,
	unix.SYS_CHOWN, unix.SYS_LCHOWN, unix.SYS_FCHOWNAT,
	unix.SYS_SETXATTR, unix.SYS_LSETXATTR, unix.SYS_REMOVEXATTR, unix.SYS_LREMOVEXATTR,
	unix.SYS_SETXATTRAT, unix.SYS_REMOVEXATTRAT, unix.SYS_FILE_SETATTR,
	unix.SYS_FCHMOD, unix.SYS_FCHOWN, unix.SYS_FSETXATTR, unix.SYS_FREMOVEXATTR, unix.SYS_UTIMENSAT,
	unix.SYS_UTIME, unix.SYS_UTIMES, unix.SYS_FUTIMESAT,
}
