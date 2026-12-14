//go:build linux

package finder

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// onBattery reports whether the computer runs on its battery now: a
// battery is there and no mains supply is online.
func onBattery() bool {
	supplies, _ := filepath.Glob("/sys/class/power_supply/*")

	battery, mains := false, false

	for _, s := range supplies {
		kind, _ := os.ReadFile(filepath.Join(s, "type"))

		switch strings.TrimSpace(string(kind)) {
		case "Battery":
			battery = true
		case "Mains", "USB":
			if online, _ := os.ReadFile(filepath.Join(s, "online")); strings.TrimSpace(string(online)) == "1" {
				mains = true
			}
		}
	}

	return battery && !mains
}

// loadIsHigh reports whether the computer is busy with something else:
// the last minute's load at or above the number of its cores (every core
// has somebody waiting for it).
func loadIsHigh() bool {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return false
	}

	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return false
	}

	load, err := strconv.ParseFloat(fields[0], 64)

	return err == nil && load >= float64(runtime.NumCPU())
}

// cpuTime is the processor time this process has used.
func cpuTime() time.Duration {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}

	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// bytesRead is what this process has read from the disk itself (not from
// the page cache).
func bytesRead() int64 {
	raw, err := os.ReadFile("/proc/self/io")
	if err != nil {
		return 0
	}

	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(line, "read_bytes: "); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)

			return n
		}
	}

	return 0
}

/*
 * LowPriority puts this process at the bottom for the processor (nice 19)
 * and for the disk (the idle class: it reads only when nobody else does).
 */
func LowPriority() error {
	if err := unix.Setpriority(unix.PRIO_PROCESS, 0, 19); err != nil {
		return err
	}

	const (
		ioprioClassIdle = 3
		ioprioWhoProc   = 1
	)

	_, _, errno := unix.Syscall(unix.SYS_IOPRIO_SET, ioprioWhoProc, 0, ioprioClassIdle<<13)
	if errno != 0 {
		return errno
	}

	return nil
}

/*
 * watchMounts tells when a drive is plugged in or out, by the kernel's
 * own signal: the mount table is readable as a file that reports a change
 * as an exceptional condition to poll (what udisks itself listens to),
 * with no bus and nothing asked of anybody in between. The folders where
 * drives appear are what is looked at after.
 */
func watchMounts(ctx context.Context, changed chan<- string) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return
	}
	defer f.Close()

	last := mountPoints(f)

	for ctx.Err() == nil {
		fds := []unix.PollFd{{Fd: int32(f.Fd()), Events: unix.POLLPRI | unix.POLLERR}}

		n, err := unix.Poll(fds, 1000)
		if err != nil && err != unix.EINTR {
			return
		}

		if n == 0 {
			continue
		}

		now := mountPoints(f)

		for p := range now {
			if !last[p] && driveLike(p) {
				send(changed, p)
			}
		}

		last = now
	}
}

// mountPoints reads the mount table from the start.
func mountPoints(f *os.File) map[string]bool {
	out := map[string]bool{}

	if _, err := f.Seek(0, 0); err != nil {
		return out
	}

	var buf bytes.Buffer
	if _, err := buf.ReadFrom(f); err != nil {
		return out
	}

	sc := bufio.NewScanner(&buf)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) > 4 {
			out[unescapeMount(fields[4])] = true
		}
	}

	return out
}

func unescapeMount(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

// driveLike is a mount point where a person's drive appears.
func driveLike(p string) bool {
	_, ok := DriveOf(filepath.Join(p, "x"))

	return ok
}

func send(ch chan<- string, dir string) {
	select {
	case ch <- dir:
	default:
	}
}

/*
 * watchFolders tells when a folder holding a known brain or skills, or
 * the folder it is in, has a name moved, made or removed (inotify). The
 * list is read again every few minutes, so what was found since is
 * watched too.
 */
func watchFolders(ctx context.Context, list func() []string, changed chan<- string) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return
	}
	defer unix.Close(fd)

	watched := map[int]string{}
	byPath := map[string]int{}

	add := func() {
		for _, d := range list() {
			if _, ok := byPath[d]; ok {
				continue
			}

			wd, err := unix.InotifyAddWatch(fd, d, unix.IN_MOVED_FROM|unix.IN_MOVED_TO|unix.IN_CREATE|unix.IN_DELETE|unix.IN_DELETE_SELF|unix.IN_MOVE_SELF|unix.IN_ONLYDIR)
			if err == nil {
				watched[wd] = d
				byPath[d] = wd
			}
		}
	}

	add()

	again := time.Now().Add(5 * time.Minute)
	buf := make([]byte, 64*1024)

	for ctx.Err() == nil {
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}

		n, _ := unix.Poll(fds, 1000)

		if time.Now().After(again) {
			add()

			again = time.Now().Add(5 * time.Minute)
		}

		if n <= 0 {
			continue
		}

		read, err := unix.Read(fd, buf)
		if err != nil || read <= 0 {
			continue
		}

		for off := 0; off+unix.SizeofInotifyEvent <= read; {
			ev := (*unix.InotifyEvent)(unsafePointer(&buf[off]))
			if d, ok := watched[int(ev.Wd)]; ok {
				send(changed, d)

				if ev.Mask&(unix.IN_DELETE_SELF|unix.IN_MOVE_SELF|unix.IN_IGNORED) != 0 {
					send(changed, filepath.Dir(d))
					delete(byPath, d)
					delete(watched, int(ev.Wd))
				}
			}

			off += unix.SizeofInotifyEvent + int(ev.Len)
		}
	}
}
