package deviceid

import "testing"

func TestAMarkedValueRoundTrips(t *testing.T) {
	id := ID{Disk: "usb-x", FSUUID: "u"}
	if back := Parse(id.String()); back != id {
		t.Errorf("%q came back as %+v", id.String(), back)
	}

	if Parse("%zz") != (ID{}) {
		t.Error("a broken line was read as an ID")
	}
}

// Windows: the volume GUID with the serial is the volume; a serial alone
// (a volume whose GUID could not be read) is not enough to say the same.
func TestAWindowsVolumeIsItsGUIDAndSerial(t *testing.T) {
	a := ID{Volume: `\\?\Volume{1b2c}\`, VolumeSerial: "6A1F22B0", FSType: "exFAT"}
	b := a

	if same, known := Same(a, b); !same || !known {
		t.Errorf("the same volume: %v %v", same, known)
	}

	b.Volume = `\\?\Volume{9999}\`
	if same, known := Same(a, b); same || !known {
		t.Errorf("another volume, same serial: %v %v", same, known)
	}

	if _, known := Same(ID{VolumeSerial: "6A1F22B0"}, ID{VolumeSerial: "6A1F22B0"}); known {
		t.Error("a serial alone was taken as knowing")
	}
}

func FuzzParse(f *testing.F) {
	f.Add("disk=usb-x&fs=u")
	f.Add("net=1&src=%2F%2Fserver%2Fshare")

	f.Fuzz(func(t *testing.T, s string) {
		id := Parse(s)
		if back := Parse(id.String()); back != id {
			t.Errorf("%q: %+v then %+v", s, id, back)
		}
	})
}

// Review 6.5: a Windows network share is its server and share, never the
// letter it is mapped at: the same share at Y: is the same, another share
// at Z: is another.
func TestAWindowsShareIsItsUNCPathNotItsLetter(t *testing.T) {
	mapped := map[string]string{`Z:`: `\\nas\brains`, `Y:`: `\\NAS\Brains\`}
	conn := func(letter string) (string, bool) { s, ok := mapped[letter]; return s, ok }

	z := shareSource(`Z:\`, conn)
	y := shareSource(`Y:\`, conn)
	unc := shareSource(`\\nas\brains\`, conn)

	if z == "" || z != y || z != unc {
		t.Errorf("one share: %q %q %q", z, y, unc)
	}

	mapped[`Z:`] = `\\other\share`
	if shareSource(`Z:\`, conn) == y {
		t.Error("another share at the same letter is the same")
	}

	if shareSource(`Q:\`, conn) != "" {
		t.Error("a letter with no share names one")
	}
}

/*
 * Review 8.3: a partition grown (gparted, lvextend, a LUKS volume made
 * larger) or moved keeps its disk's numbers: the same storage. The
 * enclosure and the partition tell apart only storage with no number of
 * its disk (a stick whose serial is made up).
 */
func TestAPartitionGrownOnADiskWithItsOwnNumbersIsTheSame(t *testing.T) {
	before := ID{WWN: "0x5002538e40a1b2c3", Disk: "nvme-Samsung_SSD_980_S64ANS0T", PartUUID: "aa-bb", FSUUID: "f00d", Size: "409600000", Start: "2048"}
	grown := before
	grown.Size, grown.Start = "819200000", "4096"

	if same, known := Same(before, grown); !same || !known {
		t.Errorf("a grown partition on the same disk: same %v known %v", same, known)
	}

	stick := ID{Model: "usb-JMicron_Generic", PartUUID: "77-01", FSUUID: "AB-CD", Size: "62521344", Start: "2048"}
	other := stick
	other.Size = "61000000"

	if same, known := Same(stick, other); same || !known {
		t.Errorf("a clone without a serial on another partition size: same %v known %v", same, known)
	}
}
