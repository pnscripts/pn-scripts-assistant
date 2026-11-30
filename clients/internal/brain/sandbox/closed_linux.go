//go:build linux

package sandbox

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

/*
 * A closed program (Spec.Closed) is held three ways, each by the kernel
 * and each inherited by everything the program starts:
 *
 * Landlock names what it may read and what it may write; everything else
 * on the disk is refused, to it and to whatever it starts. Reading
 * another process of the same person through /proc is refused by the
 * same means.
 *
 * A seccomp filter refuses what Landlock does not hold: making a socket
 * of any kind that reaches a network (and io_uring, which can make one
 * too), changing the permissions, owner, labels or dates of a file by its
 * name, and leaving the group the program is stopped with. This does not
 * depend on user namespaces, which several systems switch off for ordinary
 * programs, and it covers UDP, which Landlock learned late.
 *
 * Where the kernel offers them, Landlock also refuses TCP by itself, and
 * signals and abstract sockets to anything outside.
 *
 * What stays open without a view of its own (ownMounts): the program can
 * ask whether a file exists and how large it is anywhere it could before,
 * and on a kernel before 6.12 it can signal the person's other programs.
 */

// CanClose is whether this machine can start a program closed in: this
// binary answers as the helper, the kernel has Landlock, and the socket
// filter is written for this processor.
func CanClose() bool {
	return Enabled() && auditArch != 0
}

const readRights = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR

// always is what every program is given besides what was said: the four
// device files nothing runs without.
var always = map[string]uint64{
	"/dev/null":    unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE,
	"/dev/zero":    unix.LANDLOCK_ACCESS_FS_READ_FILE,
	"/dev/random":  unix.LANDLOCK_ACCESS_FS_READ_FILE,
	"/dev/urandom": unix.LANDLOCK_ACCESS_FS_READ_FILE,
}

/*
 * Close holds this process, and whatever it becomes, to reading beneath
 * read and write, writing beneath write, and no network. Any part that
 * cannot be put in place is an error, and nothing is half applied that
 * the caller would then run under.
 */
func Close(write, read []string, ownTmp string) error {
	abi, err := ABI()
	if err != nil {
		return err
	}

	if ownTmp != "" {
		if err := ownMounts(ownTmp, append(append([]string{}, write...), read...)); err != nil {
			return err
		}
	}

	if auditArch == 0 {
		return fmt.Errorf("no socket filter is written for this processor")
	}

	handled := writeRights(abi) | readRights
	attr := unix.LandlockRulesetAttr{Handled_access_fs: handled}

	if abi >= 4 {
		attr.Handled_access_net = unix.LANDLOCK_ACCESS_NET_BIND_TCP | unix.LANDLOCK_ACCESS_NET_CONNECT_TCP
	}

	if abi >= 6 {
		attr.Scoped = unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET | unix.LANDLOCK_SCOPE_SIGNAL
	}

	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET,
		uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if errno != 0 {
		return fmt.Errorf("could not make a Landlock ruleset: %w", errno)
	}

	defer unix.Close(int(fd))

	allow := func(path string, rights uint64, must bool) error {
		f, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
		if err != nil {
			if must {
				return fmt.Errorf("could not open %s: %w", path, err)
			}

			return nil
		}

		defer unix.Close(f)

		var st unix.Stat_t
		if unix.Fstat(f, &st) == nil && st.Mode&unix.S_IFMT != unix.S_IFDIR {
			// A file is read, run or written; nothing is made in it.
			rights &= unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE |
				unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE |
				unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
		}

		rule := unix.LandlockPathBeneathAttr{Allowed_access: rights & handled, Parent_fd: int32(f)}

		if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, fd, unix.LANDLOCK_RULE_PATH_BENEATH,
			uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
			return fmt.Errorf("could not allow %s: %w", path, errno)
		}

		return nil
	}

	// What was asked for must be there: a folder to write in that is
	// missing would leave the program writing nowhere and nobody told.
	for _, dir := range write {
		if err := allow(dir, handled, true); err != nil {
			return err
		}
	}

	for _, path := range read {
		if err := allow(path, readRights, true); err != nil {
			return err
		}
	}

	for path, rights := range always {
		if err := allow(path, rights, false); err != nil {
			return err
		}
	}

	if ownTmp != "" {
		if err := allow("/tmp", handled, true); err != nil {
			return err
		}
	}

	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("could not drop new privileges: %w", err)
	}

	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0); errno != 0 {
		return fmt.Errorf("could not confine: %w", errno)
	}

	return filter(abi, ownTmp != "")
}

/*
 * filter installs the seccomp filter, which refuses what Landlock cannot.
 * It is two dozen instructions and is written out here, because the
 * alternative is a C library:
 *
 *	a system call made the 32-bit way (or x32)   refused, every one
 *	socket(family, ...)                          the local family when
 *	                                             allowed, nothing else
 *	io_uring_setup                               refused (it can make
 *	                                             sockets and open files
 *	                                             past this filter)
 *	setsid, setpgid                              refused: nothing leaves
 *	                                             the group it is stopped
 *	                                             with
 *	chmod, chown, setxattr, utime..., by name    refused (byName)
 *	and through an open file
 *	truncate by name, on a kernel whose          refused
 *	Landlock cannot hold it (before 6.2)
 *	anything else                                as before
 *
 * socketpair is left alone: a pair has no address and reaches only
 * whoever it is handed to.
 */
func filter(abi int, localSockets bool) error {
	const (
		ld  = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
		jeq = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
		jge = unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K
		ret = unix.BPF_RET | unix.BPF_K

		allow   = unix.SECCOMP_RET_ALLOW
		refused = unix.SECCOMP_RET_ERRNO | uint32(unix.EAFNOSUPPORT)
		notHere = unix.SECCOMP_RET_ERRNO | uint32(unix.ENOSYS)
		denied  = unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)

		// Where the fields of struct seccomp_data are; of the first
		// argument the low half, which comes first on both processors
		// this is written for.
		atNumber = 0
		atArch   = 4
		atFirst  = 16
	)

	local := uint32(unix.AF_UNIX)
	if !localSockets {
		// No family has this number, so nothing equals it.
		local = 0xffff_ffff
	}

	prog := []unix.SockFilter{
		{Code: ld, K: atArch},
		{Code: jeq, K: auditArch, Jt: 1, Jf: 0},
		{Code: ret, K: denied},
		{Code: ld, K: atNumber},
		{Code: jge, K: otherABI, Jt: 0, Jf: 1},
		{Code: ret, K: denied},
	}

	// Each call refused outright: is it this one? Then no.
	never := map[uint32]uint32{unix.SYS_IO_URING_SETUP: notHere, unix.SYS_SETSID: denied, unix.SYS_SETPGID: denied}

	for _, nr := range byName {
		never[nr] = denied
	}

	if abi < 3 {
		never[unix.SYS_TRUNCATE] = denied
	}

	numbers := make([]uint32, 0, len(never))
	for nr := range never {
		numbers = append(numbers, nr)
	}

	sort.Slice(numbers, func(i, j int) bool { return numbers[i] < numbers[j] })

	for _, nr := range numbers {
		prog = append(prog,
			unix.SockFilter{Code: jeq, K: nr, Jt: 0, Jf: 1},
			unix.SockFilter{Code: ret, K: never[nr]})
	}

	prog = append(prog,
		// socket: the number is still in hand here.
		unix.SockFilter{Code: jeq, K: unix.SYS_SOCKET, Jt: 1, Jf: 0},
		unix.SockFilter{Code: ret, K: allow},
		unix.SockFilter{Code: ld, K: atFirst},
		unix.SockFilter{Code: jeq, K: local, Jt: 0, Jf: 1},
		unix.SockFilter{Code: ret, K: allow},
		unix.SockFilter{Code: ret, K: refused},
	)

	fprog := unix.SockFprog{Len: uint16(len(prog)), Filter: &prog[0]}

	if _, _, errno := unix.Syscall(unix.SYS_PRCTL, unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER,
		uintptr(unsafe.Pointer(&fprog))); errno != 0 {
		return fmt.Errorf("could not refuse the network: %w", errno)
	}

	return nil
}

// systemTop is the folders at the top of the disk a program with a view
// of its own still sees as they are; every other folder there is hidden.
var systemTop = map[string]bool{
	"usr": true, "lib": true, "lib64": true, "lib32": true, "libx32": true, "bin": true, "sbin": true,
	"etc": true, "opt": true, "proc": true, "sys": true, "dev": true,
}

/*
 * ownMounts gives this process a view of the disk of its own. tmp stands
 * where the temporary folder of everybody was. Every other folder at the
 * top of the disk that is not the system's own (the home folders, the
 * drives, /run with the session's sockets, /var) is an empty folder, and
 * in it only what keep names is put back where it was, so the places the
 * program was told stay true. A socket somebody listens on in a folder of
 * the person's is then not there to be reached by its name.
 *
 * It needs the namespaces ownPlace asks for at the start.
 */
func ownMounts(tmp string, keep []string) error {
	// Nothing done here reaches the view everybody else has.
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return fmt.Errorf("could not take a view of the disk of its own: %w", err)
	}

	// Where it stands, before that place is covered.
	wd, err := unix.Getwd()
	if err != nil {
		return fmt.Errorf("could not tell which folder this is: %w", err)
	}

	top, err := os.ReadDir("/")
	if err != nil {
		return fmt.Errorf("could not look at the top of the disk: %w", err)
	}

	var hidden []string

	for _, e := range top {
		// A link there leads into a folder that is the system's or hidden.
		if e.IsDir() && !systemTop[e.Name()] && e.Name() != "tmp" {
			hidden = append(hidden, "/"+e.Name())
		}
	}

	covered := func(path string) bool {
		if path == "/tmp" || strings.HasPrefix(path, "/tmp/") {
			return true
		}

		for _, h := range hidden {
			if path == h || strings.HasPrefix(path, h+"/") {
				return true
			}
		}

		return false
	}

	type held struct {
		path string
		fd   int
		dir  bool
	}

	hold := func(path string) (held, error) {
		fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
		if err != nil {
			return held{}, fmt.Errorf("could not open %s: %w", path, err)
		}

		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			return held{}, err
		}

		return held{path: path, fd: fd, dir: st.Mode&unix.S_IFMT == unix.S_IFDIR}, nil
	}

	own, err := hold(tmp)
	if err != nil {
		return err
	}

	var back []held

	// The shortest first: a folder is put back before what lies in it.
	sort.Strings(keep)

	for _, path := range keep {
		if !covered(path) {
			continue
		}

		h, err := hold(path)
		if err != nil {
			return err
		}

		back = append(back, h)
	}

	for _, h := range hidden {
		err := unix.Mount("tmpfs", h, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=755,size=1m")

		// A folder this person may not even enter hides itself; any
		// other folder is now an empty one, or nothing starts.
		if err == unix.EACCES || err == unix.ENOENT {
			if unix.Access(h, unix.X_OK) != nil {
				continue
			}
		}

		if err != nil {
			return fmt.Errorf("could not hide %s: %w", h, err)
		}

		var fs unix.Statfs_t

		if unix.Statfs(h, &fs) != nil || fs.Type != unix.TMPFS_MAGIC {
			return fmt.Errorf("could not hide %s: it is not the empty folder that was put over it", h)
		}
	}

	if err := unix.Mount("/proc/self/fd/"+strconv.Itoa(own.fd), "/tmp", "", unix.MS_BIND, ""); err != nil {
		return fmt.Errorf("could not show a temporary folder of its own: %w", err)
	}

	for _, h := range back {
		if h.dir {
			if err := os.MkdirAll(h.path, 0o700); err != nil {
				return fmt.Errorf("could not put %s back: %w", h.path, err)
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
				return fmt.Errorf("could not put %s back: %w", h.path, err)
			}

			f, err := os.OpenFile(h.path, os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				return fmt.Errorf("could not put %s back: %w", h.path, err)
			}

			f.Close()
		}

		if err := unix.Mount("/proc/self/fd/"+strconv.Itoa(h.fd), h.path, "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
			return fmt.Errorf("could not put %s back: %w", h.path, err)
		}
	}

	/*
	 * It still stands in the folder it was started in as that folder was
	 * before, on the disk everybody sees, and from there ".." leads up
	 * through every folder that was just hidden. So it is stood anew in
	 * the same place of its own view when that place was put back, and
	 * at the top otherwise; where neither can be done, nothing starts.
	 */
	stand := "/"

	for _, h := range back {
		if h.dir && (wd == h.path || strings.HasPrefix(wd, h.path+"/")) {
			stand = wd
		}
	}

	if !covered(wd) && stand == "/" {
		// A folder of the system's own, which was never covered.
		stand = wd
	}

	if err := unix.Chdir(stand); err != nil {
		return fmt.Errorf("could not stand in its own view of the disk: %w", err)
	}

	return noPowers()
}

/*
 * noPowers gives up what ownPlace handed this helper to arrange its view
 * with. The program that follows must not be able to arrange it back.
 */
func noPowers() error {
	if err := unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0); err != nil {
		return fmt.Errorf("could not give up the power to mount: %w", err)
	}

	head := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}

	var none [2]unix.CapUserData

	if err := unix.Capset(&head, &none[0]); err != nil {
		return fmt.Errorf("could not give up the power to mount: %w", err)
	}

	return nil
}

/*
 * ownPlace starts cmd in namespaces of its own (user, mounts, network,
 * IPC, processes), as the person it already is: the helper may then arrange its own
 * view of the disk and nobody else's.
 */
func ownPlace(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}

	// A count of processes of its own too: it can signal nothing outside,
	// and when it ends the kernel ends whatever it started.
	cmd.SysProcAttr.Cloneflags |= syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS | syscall.CLONE_NEWNET |
		syscall.CLONE_NEWIPC | syscall.CLONE_NEWPID
	cmd.SysProcAttr.UidMappings = []syscall.SysProcIDMap{{ContainerID: os.Getuid(), HostID: os.Getuid(), Size: 1}}
	cmd.SysProcAttr.GidMappings = []syscall.SysProcIDMap{{ContainerID: os.Getgid(), HostID: os.Getgid(), Size: 1}}

	// Starting a program as an ordinary person drops every power; this
	// one is kept for the helper, which gives it up before the program
	// (noPowers).
	cmd.SysProcAttr.AmbientCaps = []uintptr{unix.CAP_SYS_ADMIN}
}

var (
	ownTmpOnce sync.Once
	ownTmpCan  bool
)

/*
 * CanOwnTmp is whether a closed program can be given a temporary folder
 * of its own here. Several systems refuse an ordinary program the
 * namespaces that takes, so it is tried once, with a helper that does
 * exactly what a real start would and then ends.
 */
func CanOwnTmp() bool {
	if !CanClose() {
		return false
	}

	ownTmpOnce.Do(func() {
		self, err := os.Executable()
		if err != nil {
			return
		}

		dir, err := os.MkdirTemp("", "pn-own-tmp-")
		if err != nil {
			return
		}

		defer os.RemoveAll(dir)

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		cmd := exec.CommandContext(ctx, self, closedArg, dir, "1", "0", dir, "--", "probe")
		cmd.Env = []string{"PATH=/usr/bin:/bin"}
		ownPlace(cmd)

		ownTmpCan = cmd.Run() == nil
	})

	return ownTmpCan
}

// closedMain is the copy of this program that closes itself in and then
// becomes the command: __pn_enclose <own tmp or -> <writes> <reads> dirs... -- argv.
// The command "probe" is nothing to start: closing in was the question.
func closedMain() {
	fail := func(code int, format string, a ...any) {
		fmt.Fprintf(os.Stderr, "sandbox: "+format+"\n", a...)
		os.Exit(code)
	}

	if len(os.Args) < 6 {
		fail(126, "malformed enclosure")
	}

	nw, errW := strconv.Atoi(os.Args[3])
	nr, errR := strconv.Atoi(os.Args[4])

	if errW != nil || errR != nil || nw < 0 || nr < 0 || len(os.Args) < 5+nw+nr+2 || os.Args[5+nw+nr] != "--" {
		fail(126, "malformed enclosure")
	}

	write := os.Args[5 : 5+nw]
	read := os.Args[5+nw : 5+nw+nr]
	argv := os.Args[5+nw+nr+1:]

	if len(argv) == 0 {
		fail(126, "malformed enclosure")
	}

	tmp := os.Args[2]
	if tmp == "-" {
		tmp = ""
	}

	probe := len(argv) == 1 && argv[0] == "probe"

	program := ""

	if !probe {
		found, err := exec.LookPath(argv[0])
		if err != nil {
			fail(127, "%v", err)
		}

		program = found
	}

	if err := Close(write, read, tmp); err != nil {
		fail(126, "%v", err)
	}

	if probe {
		os.Exit(0)
	}

	err := syscall.Exec(program, argv, os.Environ())
	fail(126, "could not start %s: %v", argv[0], err)
}
