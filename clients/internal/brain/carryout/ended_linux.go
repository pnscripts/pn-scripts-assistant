package carryout

import (
	"io/fs"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"

	"pn-scripts-assistant/internal/brain/sandbox"
)

/*
 * ended starts the program, waits for it to end, and stops whatever it
 * started before its work is looked at: a helper left behind would go on
 * writing in the scratch folder while the result is taken out.
 *
 * The group is stopped while the program that led it has ended and is not
 * yet collected. Until then its number is still its own, so the signal
 * cannot reach a stranger that was given the same number meanwhile.
 * Nothing can have left the group (the filter of package sandbox).
 */
func ended(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}

	pid := cmd.Process.Pid

	for {
		var info unix.Siginfo

		err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if err != syscall.EINTR {
			break
		}
	}

	sandbox.KillGroup(pid)

	return cmd.Wait()
}

// written is how many bytes of a file are really on the disk.
func written(info fs.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return st.Blocks * 512
	}

	return info.Size()
}

// room is how many bytes the disk under a folder has free for this person.
func room(dir string) int64 {
	var st unix.Statfs_t

	if err := unix.Statfs(dir, &st); err != nil {
		return 0
	}

	return int64(st.Bavail) * int64(st.Bsize)
}

/*
 * dataFrom is the next stretch of a file that was written, from at on:
 * where it begins and where the hole after it begins, both at most size.
 * A disk that keeps no holes says the whole file is written.
 */
func dataFrom(f *os.File, at, size int64) (data, hole int64) {
	data, err := unix.Seek(int(f.Fd()), at, unix.SEEK_DATA)
	if err == unix.ENXIO {
		// Nothing written from here to the end.
		return size, size
	}

	if err != nil || data < at {
		return at, size
	}

	hole, err = unix.Seek(int(f.Fd()), data, unix.SEEK_HOLE)
	if err != nil || hole <= data {
		return data, size
	}

	return min(data, size), min(hole, size)
}
