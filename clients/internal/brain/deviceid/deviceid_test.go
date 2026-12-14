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
