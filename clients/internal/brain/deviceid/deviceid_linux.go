//go:build linux

package deviceid

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Of is the ID of the storage path is on; an empty ID when it cannot be told.
func Of(path string) ID {
	var st unix.Statx_t

	mnt := -1
	if err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_MNT_ID, &st); err == nil && st.Mask&unix.STATX_MNT_ID != 0 {
		mnt = int(st.Mnt_id)
	}

	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}

	return ofLinux("/", path, mnt)
}

// networkTypes are filesystems whose storage is on another computer.
var networkTypes = map[string]bool{
	"nfs": true, "nfs4": true, "cifs": true, "smb3": true, "smbfs": true, "9p": true, "ceph": true,
	"glusterfs": true, "davfs": true, "fuse.sshfs": true, "fuse.rclone": true, "fuse.davfs2": true,
	"afs": true, "fuse.gvfsd-fuse": true,
}

type mountLine struct {
	id         int
	majmin     string
	mountPoint string
	fstype     string
	source     string
}

/*
 * ofLinux reads the ID from the system tree under root (a fake one in the
 * tests). The mount is the one statx named (mnt), else the deepest mount
 * point holding path.
 */
func ofLinux(root, path string, mnt int) ID {
	lines := readMountInfo(filepath.Join(root, "proc/self/mountinfo"))

	var m *mountLine

	for i := range lines {
		l := &lines[i]
		if mnt >= 0 && l.id == mnt {
			m = l

			break
		}

		if mnt < 0 && within(path, l.mountPoint) && (m == nil || len(l.mountPoint) > len(m.mountPoint)) {
			m = l
		}
	}

	if m == nil {
		return ID{}
	}

	id := ID{FSType: m.fstype}

	if networkTypes[m.fstype] {
		id.Network, id.Source = true, m.source

		return id
	}

	// The partition: by its numbers, or (btrfs, device mapper: an
	// anonymous number) by the device the mount came from.
	var dev string

	if !strings.HasPrefix(m.majmin, "0:") {
		dev = resolve(filepath.Join(root, "sys/dev/block", m.majmin))
	} else if strings.HasPrefix(m.source, "/dev/") {
		name := m.source
		if real, err := filepath.EvalSymlinks(filepath.Join(root, name)); err == nil {
			name = real
		}

		dev = resolve(filepath.Join(root, "sys/class/block", filepath.Base(name)))
	}

	if dev == "" {
		return id
	}

	part := filepath.Base(dev)

	disk := part
	if _, err := os.Stat(filepath.Join(dev, "partition")); err == nil {
		disk = filepath.Base(filepath.Dir(dev))
	}

	byID := filepath.Join(root, "dev/disk/by-id")
	id.PartUUID = pointingTo(filepath.Join(root, "dev/disk/by-partuuid"), part)
	id.FSUUID = pointingTo(filepath.Join(root, "dev/disk/by-uuid"), part)

	shared := sharedSerials(byID)

	var names, models []string

	for _, name := range namesPointingTo(byID, disk) {
		switch {
		case strings.HasPrefix(name, "wwn-"):
			if id.WWN == "" {
				id.WWN = strings.TrimPrefix(name, "wwn-")
			}
		case madeUp(serialOf(name)) || shared[serialOf(name)]:
			// A bridge's or a cheap stick's made-up serial, or one two
			// disks present now share: no number of this disk. What
			// is left of the name is the enclosure it is in.
			if model := modelOf(name); model != "" {
				models = append(models, model)
			}
		default:
			names = append(names, name)
		}
	}

	sort.Strings(names)
	id.Disk = strings.Join(names, ",")

	// Only for a disk with no number of its own: one with a serial is
	// told apart by it.
	if id.Disk == "" && id.WWN == "" {
		sort.Strings(models)
		id.Model = strings.Join(models, ",")
	}

	id.Size = readNumber(filepath.Join(dev, "size"))
	id.Start = readNumber(filepath.Join(dev, "start"))

	return id
}

/*
 * serialOf is the serial part of a by-id name: "usb-Vendor_Model_SERIAL-0:0"
 * and "ata-Model_SERIAL" give SERIAL. udev builds the names from the disk's
 * own serial, so two names of one disk carry the same one.
 */
func serialOf(name string) string {
	if i := strings.LastIndex(name, "-0:"); i > 0 && strings.HasPrefix(name, "usb-") {
		name = name[:i]
	}

	if i := strings.LastIndexByte(name, '_'); i >= 0 {
		return name[i+1:]
	}

	return name
}

// madeUp reports whether a serial is one firmware makes up: short, one
// character repeated, or a known placeholder.
func madeUp(serial string) bool {
	s := strings.ToUpper(serial)
	if len(s) < 4 {
		return true
	}

	if strings.Count(s, s[:1]) == len(s) {
		return true
	}

	for _, p := range []string{"0123456789ABCDEF", "123456789ABC", "0123456789", "123456789", "AAAAAAAAAAAA", "FFFFFFFFFFFF", "DEFAULT", "SERIAL"} {
		if s == p {
			return true
		}
	}

	return false
}

// sharedSerials is every serial two different disks present now carry.
func sharedSerials(byID string) map[string]bool {
	entries, err := os.ReadDir(byID)
	if err != nil {
		return nil
	}

	owner := map[string]string{}
	shared := map[string]bool{}

	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "wwn-") || strings.Contains(name, "-part") {
			continue
		}

		to, err := os.Readlink(filepath.Join(byID, name))
		if err != nil {
			continue
		}

		serial, disk := serialOf(name), filepath.Base(to)
		if was, ok := owner[serial]; ok && was != disk {
			shared[serial] = true
		}

		owner[serial] = disk
	}

	return shared
}

func within(path, dir string) bool {
	return path == dir || dir == "/" || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

func resolve(link string) string {
	real, err := filepath.EvalSymlinks(link)
	if err != nil {
		return ""
	}

	return real
}

// pointingTo is the name of the first link in dir that points to device.
func pointingTo(dir, device string) string {
	names := namesPointingTo(dir, device)
	if len(names) == 0 {
		return ""
	}

	return names[0]
}

func namesPointingTo(dir, device string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var out []string

	for _, e := range entries {
		to, err := os.Readlink(filepath.Join(dir, e.Name()))
		if err == nil && filepath.Base(to) == device {
			out = append(out, e.Name())
		}
	}

	return out
}

// readMountInfo reads /proc/self/mountinfo: "id parent maj:min root
// mountpoint options [optional…] - fstype source superoptions".
func readMountInfo(path string) []mountLine {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var out []mountLine

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)

	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 {
			continue
		}

		dash := -1

		for i := 6; i < len(fields); i++ {
			if fields[i] == "-" {
				dash = i

				break
			}
		}

		if dash < 0 || dash+2 >= len(fields) {
			continue
		}

		id, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}

		out = append(out, mountLine{
			id: id, majmin: fields[2], mountPoint: unescape(fields[4]),
			fstype: fields[dash+1], source: unescape(fields[dash+2]),
		})
	}

	return out
}

// unescape undoes mountinfo's octal escapes (\040 is a space).
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}

	var b strings.Builder

	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3

				continue
			}
		}

		b.WriteByte(s[i])
	}

	return b.String()
}

// modelOf is a by-id name without its serial: "usb-JMicron_Generic_0123-0:0"
// gives "usb-JMicron_Generic".
func modelOf(name string) string {
	if i := strings.LastIndex(name, "-0:"); i > 0 && strings.HasPrefix(name, "usb-") {
		name = name[:i]
	}

	if i := strings.LastIndexByte(name, '_'); i > 0 {
		return name[:i]
	}

	return ""
}

// readNumber is a whole number the kernel shows in a file, as text; empty
// when there is none.
func readNumber(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}

	s := strings.TrimSpace(string(raw))
	if _, err := strconv.ParseUint(s, 10, 64); err != nil {
		return ""
	}

	return s
}
