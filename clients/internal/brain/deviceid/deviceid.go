/*
 * Package deviceid names the storage a folder is on by the strongest
 * numbers the system gives it, never by its name or where it is mounted:
 * a stick renamed, plugged into another port or mounted elsewhere is the
 * same stick, and another stick with the same name at the same place, or
 * a clone written from it byte for byte, is not (owner 14.12.2026:
 * „Всичко трябва да има уникален номер“).
 *
 * Read only, without root: what the kernel and udev already show every
 * account (/proc/self/mountinfo, /sys, /dev/disk/by-*) on Linux, the
 * volume's GUID and serial on Windows.
 */
package deviceid

import (
	"net/url"
	"strings"
)

// ID is what a folder's storage is known by. Disk is the disk's own names
// as udev gives them from its serial (usb-…, ata-…, nvme-…, comma
// separated; made-up serials left out), WWN its world
// wide name; PartUUID and FSUUID the partition's and the filesystem's;
// Volume the Windows volume GUID and VolumeSerial its serial. A network
// share is its server and export (Source); FSType says what it is.
type ID struct {
	Disk         string
	WWN          string
	PartUUID     string
	FSUUID       string
	Volume       string
	VolumeSerial string
	Network      bool
	Source       string
	FSType       string

	/*
	 * What tells apart storage with no number of its own (coordinator
	 * 14.12.2026 (b)): Model is the enclosure, the by-id names whose
	 * serial is made up with the serial taken off (usb-JMicron_Generic);
	 * Size and Start the partition's, in sectors. None names a storage by
	 * itself; where two looks both carry one and it differs, they are two.
	 */
	Model string
	Size  string
	Start string
}

// Strong reports whether anything in the ID names this storage and no
// other: a filesystem with none (tmpfs, an overlay) is known by nothing.
func (a ID) Strong() bool {
	return a.Disk != "" || a.WWN != "" || a.PartUUID != "" || a.FSUUID != "" || a.Volume != "" ||
		(a.Network && a.Source != "")
}

/*
 * Same reports whether two IDs are the same storage, and whether that is
 * known at all. Every number both carry must be equal, and at least one
 * must be carried by both: a clone has the filesystem's number and not
 * the disk's, and is another storage. Known is false when the two share
 * no number (a weak ID, or one read where the system said nothing).
 */
func Same(a, b ID) (same, known bool) {
	if a.Network || b.Network {
		if !a.Network || !b.Network {
			return false, a.Strong() && b.Strong()
		}

		return a.Source == b.Source && a.FSType == b.FSType, a.Source != "" && b.Source != ""
	}

	/*
	 * The enclosure and the partition: never a number of a storage, but
	 * different where both are known is two (a clone without a serial).
	 * Only where neither carries a number of its disk: a partition grown
	 * or moved on a disk known by its serial or world wide name is the
	 * same storage (review 8.3).
	 */
	if a.Disk == "" && a.WWN == "" && b.Disk == "" && b.WWN == "" {
		for _, pair := range [][2]string{{a.Model, b.Model}, {a.Size, b.Size}, {a.Start, b.Start}} {
			if pair[0] != "" && pair[1] != "" && pair[0] != pair[1] {
				return false, a.Strong() && b.Strong()
			}
		}
	}

	shared := 0

	// A disk has several names (usb-…, ata-…, nvme-…), not all of them
	// every time it is seen: any name both carry is the same disk, and
	// none in common (both carrying some) is another.
	if a.Disk != "" && b.Disk != "" {
		if !anyShared(strings.Split(a.Disk, ","), strings.Split(b.Disk, ",")) {
			return false, true
		}

		shared++
	}

	for _, pair := range [][2]string{
		{a.WWN, b.WWN}, {a.PartUUID, b.PartUUID}, {a.FSUUID, b.FSUUID},
		{a.Volume, b.Volume}, {a.VolumeSerial, b.VolumeSerial},
	} {
		if pair[0] == "" || pair[1] == "" {
			continue
		}

		if pair[0] != pair[1] {
			return false, true
		}

		shared++
	}

	// A serial alone (a Windows volume serial, a card reader's) is not
	// enough to call two the same.
	if shared == 0 || (shared == 1 && a.VolumeSerial != "" && a.VolumeSerial == b.VolumeSerial && a.Volume == "") {
		return false, false
	}

	return true, true
}

func anyShared(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}

	return false
}

// String writes the ID as one line (for a record): name=value pairs.
func (a ID) String() string {
	v := url.Values{}

	set := func(k, s string) {
		if s != "" {
			v.Set(k, s)
		}
	}

	set("disk", a.Disk)
	set("wwn", a.WWN)
	set("part", a.PartUUID)
	set("fs", a.FSUUID)
	set("vol", a.Volume)
	set("serial", a.VolumeSerial)
	set("src", a.Source)
	set("type", a.FSType)
	set("model", a.Model)
	set("size", a.Size)
	set("start", a.Start)

	if a.Network {
		v.Set("net", "1")
	}

	return v.Encode()
}

// Parse reads what String wrote; anything else is an empty ID.
func Parse(s string) ID {
	v, err := url.ParseQuery(strings.TrimSpace(s))
	if err != nil {
		return ID{}
	}

	return ID{
		Disk: v.Get("disk"), WWN: v.Get("wwn"), PartUUID: v.Get("part"), FSUUID: v.Get("fs"),
		Volume: v.Get("vol"), VolumeSerial: v.Get("serial"), Source: v.Get("src"), FSType: v.Get("type"),
		Network: v.Get("net") == "1",
		Model:   v.Get("model"), Size: v.Get("size"), Start: v.Get("start"),
	}
}

/*
 * shareSource is a Windows network share by its server and share
 * (\\server\share, in lower case), from the root of its volume: a UNC root
 * as it is, a mapped letter through connection (WNetGetConnection). Empty
 * when it cannot be told.
 */
func shareSource(root string, connection func(letter string) (string, bool)) string {
	unc := root

	if !strings.HasPrefix(root, `\\`) {
		if len(root) < 2 || root[1] != ':' {
			return ""
		}

		var ok bool
		if unc, ok = connection(strings.ToUpper(root[:2])); !ok {
			return ""
		}
	}

	return strings.ToLower(strings.TrimRight(unc, `\`))
}
