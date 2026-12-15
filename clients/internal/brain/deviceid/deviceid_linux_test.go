//go:build linux

package deviceid

import (
	"os"
	"path/filepath"
	"testing"
)

// A fake system: /proc/self/mountinfo, /sys/dev/block, /sys/block and
// /dev/disk/by-* as the kernel and udev lay them out.
type fakeSystem struct {
	t    *testing.T
	root string
}

func newFake(t *testing.T) *fakeSystem {
	return &fakeSystem{t: t, root: t.TempDir()}
}

func (f *fakeSystem) file(rel, body string) {
	p := filepath.Join(f.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeSystem) link(rel, to string) {
	p := filepath.Join(f.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}

	os.Remove(p)

	if err := os.Symlink(to, p); err != nil {
		f.t.Fatal(err)
	}
}

// disk lays out one disk with one partition at maj:min, with the ids udev
// would give it ("" leaves one out).
func (f *fakeSystem) disk(name, part, majmin, byID, wwn, partUUID, fsUUID string) {
	f.file("sys/devices/pci0000:00/usb1/"+name+"/"+part+"/partition", "1\n")
	f.link("sys/dev/block/"+majmin, "../../devices/pci0000:00/usb1/"+name+"/"+part)
	f.link("sys/class/block/"+part, "../../devices/pci0000:00/usb1/"+name+"/"+part)

	if byID != "" {
		f.link("dev/disk/by-id/"+byID, "../../"+name)
		f.link("dev/disk/by-id/"+byID+"-part1", "../../"+part)
	}

	if wwn != "" {
		f.link("dev/disk/by-id/wwn-"+wwn, "../../"+name)
	}

	if partUUID != "" {
		f.link("dev/disk/by-partuuid/"+partUUID, "../../"+part)
	}

	if fsUUID != "" {
		f.link("dev/disk/by-uuid/"+fsUUID, "../../"+part)
	}
}

func (f *fakeSystem) mounts(lines string) { f.file("proc/self/mountinfo", lines) }

func (f *fakeSystem) of(path string, mnt int) ID {
	return ofLinux(f.root, path, mnt)
}

const stickLine = "36 25 0:31 / /run/user/1000 rw - tmpfs tmpfs rw\n" +
	"90 29 8:17 / /media/u/STICK rw,nosuid - vfat /dev/sdb1 rw\n"

func TestAStickIsKnownByItsDiskPartitionAndFilesystem(t *testing.T) {
	f := newFake(t)
	f.disk("sdb", "sdb1", "8:17", "usb-SanDisk_Cruzer_4C5300011-0:0", "", "1a2b3c4d-01", "6A1F-22B0")
	f.mounts(stickLine)

	id := f.of("/media/u/STICK/Brain", 90)

	if id.Disk != "usb-SanDisk_Cruzer_4C5300011-0:0" || id.PartUUID != "1a2b3c4d-01" || id.FSUUID != "6A1F-22B0" {
		t.Fatalf("%+v", id)
	}

	if !id.Strong() {
		t.Error("a stick with a serial is not strongly known")
	}
}

func TestTheSameStickAgainIsTheSameAndAnotherIsNot(t *testing.T) {
	f := newFake(t)
	f.disk("sdb", "sdb1", "8:17", "usb-SanDisk_Cruzer_4C5300011-0:0", "", "1a2b3c4d-01", "6A1F-22B0")
	f.mounts(stickLine)
	first := f.of("/media/u/STICK/Brain", 90)

	// Re-plugged: another device letter, another mount, renamed label.
	g := newFake(t)
	g.disk("sdc", "sdc1", "8:33", "usb-SanDisk_Cruzer_4C5300011-0:0", "", "1a2b3c4d-01", "6A1F-22B0")
	g.mounts("120 29 8:33 / /media/u/RENAMED rw - vfat /dev/sdc1 rw\n")
	again := g.of("/media/u/RENAMED/Brain", 120)

	if same, known := Same(first, again); !same || !known {
		t.Errorf("the same stick re-plugged and renamed: same %v known %v", same, known)
	}

	// A clone written byte for byte onto another stick: the filesystem and
	// partition numbers come along, the disk's serial does not.
	h := newFake(t)
	h.disk("sdb", "sdb1", "8:17", "usb-SanDisk_Cruzer_99887766-0:0", "", "1a2b3c4d-01", "6A1F-22B0")
	h.mounts(stickLine)
	clone := h.of("/media/u/STICK/Brain", 90)

	if same, known := Same(first, clone); same || !known {
		t.Errorf("a clone on another stick: same %v known %v", same, known)
	}

	// Another stick with the same label at the same place.
	k := newFake(t)
	k.disk("sdb", "sdb1", "8:17", "usb-Kingston_DT_0011", "", "77aa-01", "1111-2222")
	k.mounts(stickLine)
	other := k.of("/media/u/STICK/Brain", 90)

	if same, _ := Same(first, other); same {
		t.Error("another stick with the same name was taken for it")
	}
}

func TestAnInternalDiskByWWNAndAnSDCardInAReader(t *testing.T) {
	f := newFake(t)
	f.disk("nvme0n1", "nvme0n1p2", "259:2", "nvme-Samsung_SSD_980_S64ANS0T", "0x5002538e40a1b2c3", "aa-bb", "f00d-uuid")
	f.mounts("26 1 259:2 / / rw - ext4 /dev/nvme0n1p2 rw\n")

	id := f.of("/home/you/brain", 26)
	if id.WWN != "0x5002538e40a1b2c3" || !id.Strong() {
		t.Errorf("internal disk %+v", id)
	}

	// Two cards in one reader share the reader's serial; the cards' own
	// filesystems tell them apart.
	a, b := newFake(t), newFake(t)
	a.disk("sdd", "sdd1", "8:49", "usb-Generic_STORAGE_DEVICE_000000000819-0:0", "", "", "AAAA-1111")
	b.disk("sdd", "sdd1", "8:49", "usb-Generic_STORAGE_DEVICE_000000000819-0:0", "", "", "BBBB-2222")
	a.mounts("70 29 8:49 / /media/u/SD rw - exfat /dev/sdd1 rw\n")
	b.mounts("70 29 8:49 / /media/u/SD rw - exfat /dev/sdd1 rw\n")

	if same, known := Same(a.of("/media/u/SD/B", 70), b.of("/media/u/SD/B", 70)); same || !known {
		t.Errorf("two cards in one reader: same %v known %v", same, known)
	}
}

func TestANetworkShareIsKnownByItsServerAndExport(t *testing.T) {
	f := newFake(t)
	f.mounts("88 29 0:55 / /mnt/nas rw - nfs4 nas.local:/export/brains rw\n" +
		"89 29 0:56 / /mnt/smb rw - cifs //server/share rw\n")

	nfs := f.of("/mnt/nas/Brain", 88)
	if !nfs.Network || nfs.Source != "nas.local:/export/brains" || !nfs.Strong() {
		t.Errorf("nfs %+v", nfs)
	}

	if same, known := Same(nfs, f.of("/mnt/smb/Brain", 89)); same || !known {
		t.Errorf("two shares: same %v known %v", same, known)
	}
}

func TestAFilesystemWithoutIDsIsWeakAndNeverSaidToBeTheSame(t *testing.T) {
	f := newFake(t)
	f.mounts("40 29 0:40 / /media/STICK rw - tmpfs tmpfs rw\n")

	a := f.of("/media/STICK/Brain", 40)
	if a.Strong() {
		t.Errorf("tmpfs is strongly known: %+v", a)
	}

	if _, known := Same(a, a); known {
		t.Error("two weak identities are said to be known the same")
	}
}

func TestBtrfsIsFoundThroughItsSourceDevice(t *testing.T) {
	f := newFake(t)
	f.disk("sda", "sda2", "8:2", "ata-WDC_WD10_WD-WCC6Y1", "0x50014ee2b5", "cc-dd", "btrfs-uuid-1")
	f.mounts("30 1 0:33 /@home /home rw - btrfs /dev/sda2 rw\n")

	id := f.of("/home/you/Brain", 30)
	if id.FSUUID != "btrfs-uuid-1" || id.WWN != "0x50014ee2b5" {
		t.Errorf("btrfs %+v", id)
	}
}

/*
 * Review 6.1: a disk behind a USB bridge has the ata- and wwn- names only
 * while the bridge passes its numbers through; on another port or driver
 * it is the bridge's own name, with a made-up serial that every enclosure
 * of that model shares. Neither is another disk: what both looks carry is
 * compared, and a made-up serial is no number.
 */
func TestADiskBehindABridgeIsTheSameWithOrWithoutItsOwnNames(t *testing.T) {
	f := newFake(t)
	f.disk("sdb", "sdb1", "8:17", "ata-ST1000LM024_HN-M101MBB_S2ZWJ9JGA03761", "0x50004cf210d77520", "cce4-05", "c8fc-uuid")
	f.link("dev/disk/by-id/usb-JMicron_Generic_0123456789ABCDEF-0:0", "../../sdb")
	f.mounts("90 29 8:17 / /media/u/HDD rw - ext4 /dev/sdb1 rw\n")
	through := f.of("/media/u/HDD/Brain", 90)

	g := newFake(t)
	g.disk("sdc", "sdc1", "8:33", "usb-JMicron_Generic_0123456789ABCDEF-0:0", "", "cce4-05", "c8fc-uuid")
	g.mounts("91 29 8:33 / /media/u/HDD rw - ext4 /dev/sdc1 rw\n")
	bridgeOnly := g.of("/media/u/HDD/Brain", 91)

	if same, known := Same(through, bridgeOnly); !same || !known {
		t.Errorf("the same disk without its own names: same %v known %v (%+v / %+v)", same, known, through, bridgeOnly)
	}

	// Another disk in another enclosure of the same model: the made-up
	// serial says nothing, its filesystem does.
	h := newFake(t)
	h.disk("sdc", "sdc1", "8:33", "usb-JMicron_Generic_0123456789ABCDEF-0:0", "", "9999-01", "other-uuid")
	h.mounts("91 29 8:33 / /media/u/HDD rw - ext4 /dev/sdc1 rw\n")

	if same, _ := Same(bridgeOnly, h.of("/media/u/HDD/Brain", 91)); same {
		t.Error("another disk in the same model of enclosure was taken for it")
	}
}

// Two sticks of one model present at once with the same serial: it is
// not a number of either.
func TestASerialTwoDisksShareIsNoNumber(t *testing.T) {
	f := newFake(t)
	f.disk("sdb", "sdb1", "8:17", "usb-Cheap_Flash_AA11-0:0", "", "", "u1")
	f.disk("sdc", "sdc1", "8:33", "usb-Cheap_Flash_AA11-0:1", "", "", "u2")
	f.mounts("90 29 8:17 / /media/u/A rw - vfat /dev/sdb1 rw\n")

	if id := f.of("/media/u/A/Brain", 90); id.Disk != "" {
		t.Errorf("a shared serial was kept as the disk's number: %q", id.Disk)
	}
}

// geometry gives the partition its size and start, in sectors, as the
// kernel shows them under /sys.
func (f *fakeSystem) geometry(name, part, size, start string) {
	f.file("sys/devices/pci0000:00/usb1/"+name+"/"+part+"/size", size+"\n")
	f.file("sys/devices/pci0000:00/usb1/"+name+"/"+part+"/start", start+"\n")
}

/*
 * Coordinator 14.12.2026 (b): a clone of a stick whose serial is made up
 * carries the partition's and the filesystem's numbers and no number of
 * its own. What still tells it apart is the enclosure it is in (the by-id
 * name with the made-up serial taken off) and the partition's size and
 * start: where both looks carry one and they differ, it is another
 * storage. Only a clone in the same model of enclosure with the same
 * partition is not told apart (the known limit, docs/known-limits).
 */
func TestACloneWithoutASerialIsToldApartByEnclosureAndPartition(t *testing.T) {
	stickOf := func(byID, size, start string) ID {
		f := newFake(t)
		f.disk("sdb", "sdb1", "8:17", byID, "", "1a2b-01", "6A1F-22B0")
		f.geometry("sdb", "sdb1", size, start)
		f.mounts(stickLine)

		return f.of("/media/u/STICK/Brain", 90)
	}

	brain := stickOf("usb-JMicron_Generic_0123456789ABCDEF-0:0", "62521344", "2048")

	if brain.Model != "usb-JMicron_Generic" || brain.Size != "62521344" || brain.Start != "2048" {
		t.Fatalf("enclosure and partition not read: %+v", brain)
	}

	if back := Parse(brain.String()); back != brain {
		t.Errorf("written and read back: %+v, was %+v", back, brain)
	}

	for what, other := range map[string]ID{
		"in another enclosure":         stickOf("usb-Realtek_RTL9210_0123456789ABCDEF-0:0", "62521344", "2048"),
		"with another partition size":  stickOf("usb-JMicron_Generic_0123456789ABCDEF-0:0", "61000000", "2048"),
		"with its partition elsewhere": stickOf("usb-JMicron_Generic_0123456789ABCDEF-0:0", "62521344", "4096"),
	} {
		if same, known := Same(brain, other); same || !known {
			t.Errorf("a clone %s: same %v known %v", what, same, known)
		}
	}

	if same, known := Same(brain, stickOf("usb-JMicron_Generic_0123456789ABCDEF-0:0", "62521344", "2048")); !same || !known {
		t.Errorf("the same stick again: same %v known %v", same, known)
	}

	// Read on a system that shows no size (an older record): not compared.
	if same, known := Same(brain, ID{PartUUID: "1a2b-01", FSUUID: "6A1F-22B0"}); !same || !known {
		t.Errorf("a record without enclosure and partition: same %v known %v", same, known)
	}
}

// A disk with a serial of its own keeps its names as its number; its
// model is not another one, and the bridge case stays the same disk.
func TestADiskWithItsOwnSerialHasNoEnclosureName(t *testing.T) {
	f := newFake(t)
	f.disk("sdb", "sdb1", "8:17", "usb-SanDisk_Cruzer_4C5300011-0:0", "", "1a2b3c4d-01", "6A1F-22B0")
	f.mounts(stickLine)

	if id := f.of("/media/u/STICK/Brain", 90); id.Model != "" {
		t.Errorf("a disk with its own serial was given an enclosure name: %+v", id)
	}

	g := newFake(t)
	g.disk("sdb", "sdb1", "8:17", "ata-ST1000LM024_HN-M101MBB_S2ZWJ9JGA03761", "0x50004cf210d77520", "cce4-05", "c8fc-uuid")
	g.link("dev/disk/by-id/usb-JMicron_Generic_0123456789ABCDEF-0:0", "../../sdb")
	g.geometry("sdb", "sdb1", "1953521664", "2048")
	g.mounts("90 29 8:17 / /media/u/HDD rw - ext4 /dev/sdb1 rw\n")

	h := newFake(t)
	h.disk("sdc", "sdc1", "8:33", "usb-JMicron_Generic_0123456789ABCDEF-0:0", "", "cce4-05", "c8fc-uuid")
	h.geometry("sdc", "sdc1", "1953521664", "2048")
	h.mounts("91 29 8:33 / /media/u/HDD rw - ext4 /dev/sdc1 rw\n")

	if same, known := Same(g.of("/media/u/HDD/Brain", 90), h.of("/media/u/HDD/Brain", 91)); !same || !known {
		t.Errorf("the same disk behind its bridge: same %v known %v", same, known)
	}
}
