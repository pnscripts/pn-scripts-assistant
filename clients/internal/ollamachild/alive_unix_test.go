//go:build unix

package ollamachild

import "syscall"

// alive is whether a process with this pid still runs (a zombie nobody
// waited for counts as gone: it runs nothing).
func alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}

	return !zombie(pid)
}
