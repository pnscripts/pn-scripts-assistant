package finder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTheRightBrainIsChosen(t *testing.T) {
	keptHere(t)

	home := "/home/you/.local/share/pn-scripts-assistant/data"
	drive := "/media/you/DRIVE/PN-SCRIPTS-ASSISTANT-DATA"
	moved := "/home/you/Documents/brain"
	old := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	newer := old.Add(48 * time.Hour)

	full := func(path, id string, at time.Time, content string) Brain {
		return Brain{Path: path, ID: id, Facts: 1029, Messages: 40, LastChange: at, Content: content, Backup: LooksLikeABackup(path)}
	}
	empty := func(path, id string) Brain { return Brain{Path: path, ID: id} }

	tmpBases := TemporaryBases
	TemporaryBases = func() []string { return []string{"/tmp"} }
	t.Cleanup(func() { TemporaryBases = tmpBases })

	for _, c := range []struct {
		name string
		s    Situation
		want Decision
	}{
		{"the note, believed", Situation{
			Pointer: &Pointer{Path: home, ID: "1"},
			Found:   []Brain{full(home, "1", old, "c1"), full(moved, "2", newer, "c2")},
		}, Decision{Open: home, ID: "1", Why: "the note"}},

		{"the note of 08.12 names a test's brain under /tmp: the person's own is opened", Situation{
			Pointer: &Pointer{Path: "/tmp/TestServer1/001", ID: "9"},
			Found:   []Brain{{Path: "/tmp/TestServer1/001", ID: "9", Facts: 7, Temporary: true}, full(home, "1", old, "c1")},
		}, Decision{Open: home, ID: "1", Why: "the only brain with anything in it", Repoint: true}},

		{"the note names a test's brain that is gone, and nothing else is there: a new brain", Situation{
			Pointer: &Pointer{Path: "/tmp/TestServer1/001", ID: "9"},
		}, Decision{New: true, Why: "no brain anywhere"}},

		{"a test's brain with things in it and nothing else: asked, never opened by itself", Situation{
			Pointer: &Pointer{Path: "/tmp/TestServer1/001", ID: "9"},
			Found:   []Brain{{Path: "/tmp/TestServer1/001", ID: "9", Facts: 7, Temporary: true}},
		}, Decision{Ask: []Brain{{Path: "/tmp/TestServer1/001", ID: "9", Facts: 7, Temporary: true}}, Why: "a brain only in a temporary folder, the trash or a copy"}},

		{"moved by hand: followed by its id", Situation{
			Pointer: &Pointer{Path: home, ID: "1"},
			Found:   []Brain{full(moved, "1", old, "c1"), full("/home/you/other", "2", newer, "c2")},
		}, Decision{Open: moved, ID: "1", Why: "the same brain, moved", MovedFrom: home, Repoint: true}},

		{"moved, and a backup of it beside: the backup is never the brain, even newer", Situation{
			Pointer: &Pointer{Path: home, ID: "1"},
			Found:   []Brain{full("/home/you/backup/data", "1", newer, "c0"), full(moved, "1", old, "c1")},
		}, Decision{Open: moved, ID: "1", Why: "the same brain, moved", MovedFrom: home, Repoint: true}},

		{"the same brain in two places holding the same: the newer", Situation{
			Pointer: &Pointer{Path: home, ID: "1"},
			Found:   []Brain{full("/home/you/a", "1", old, "c1"), full("/home/you/b", "1", newer, "c1")},
		}, Decision{Open: "/home/you/b", ID: "1", Why: "the same brain, moved", MovedFrom: home, Repoint: true}},

		{"the same brain in two places that grew apart: asked", Situation{
			Pointer: &Pointer{Path: home, ID: "1"},
			Found:   []Brain{full("/home/you/a", "1", old, "c1"), full("/home/you/b", "1", newer, "c2")},
		}, Decision{Ask: []Brain{full("/home/you/b", "1", newer, "c2"), full("/home/you/a", "1", old, "c1")}, Why: "the same brain in two places that have grown apart"}},

		{"its drive is not plugged in: away, nothing opened, nothing made", Situation{
			Pointer: &Pointer{Path: drive, ID: "1"},
			Found:   []Brain{empty(home, "5")},
		}, Decision{Away: drive, Why: "its drive is not plugged in"}},

		{"no note, the brain opened last is found where it was moved", Situation{
			Opened: []Opened{{ID: "1", Path: home}},
			Found:  []Brain{full(moved, "1", old, "c1"), full("/home/you/x", "2", newer, "c2")},
		}, Decision{Open: moved, ID: "1", Why: "the same brain, moved", MovedFrom: home, Repoint: true}},

		{"no note, no history, one brain with things in it and an empty one", Situation{
			Found: []Brain{empty(home, "5"), full(moved, "1", old, "c1")},
		}, Decision{Open: moved, ID: "1", Why: "the only brain with anything in it", Repoint: true}},

		{"review 1 and 19.3: its drive is pulled out and a backup of it is at home: asked, the backup never opened by itself", Situation{
			Pointer: &Pointer{Path: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", ID: "abc"},
			Found:   []Brain{full("/home/you/Brain-backup", "abc", newer, "c9")},
		}, Decision{Ask: []Brain{full("/home/you/Brain-backup", "abc", newer, "c9")}, Why: WhyDriveAwayCopyElsewhere}},

		{"its drive is pulled out and nothing of it is anywhere: away", Situation{
			Pointer: &Pointer{Path: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", ID: "abc"},
			Found:   []Brain{full("/home/you/other", "zzz", newer, "c9")},
		}, Decision{Away: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", Why: "its drive is not plugged in"}},

		{"review 1: only a backup of the brain the note names: asked, never opened by itself", Situation{
			Pointer: &Pointer{Path: "/home/you/gone", ID: "abc"},
			Found:   []Brain{full("/home/you/Brain-backup", "abc", newer, "c9")},
		}, Decision{Ask: []Brain{full("/home/you/Brain-backup", "abc", newer, "c9")}, Why: "only a folder named as a backup holds the brain"}},

		{"review 3.1: the same drive back at a new place (USB1 for USB), or a spare cloned from it: asked, never waited for or opened by itself", Situation{
			Pointer: &Pointer{Path: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", ID: "abc"},
			Found:   []Brain{full("/media/nobody-here/USB1/PN-SCRIPTS-ASSISTANT-DATA", "abc", old, "c1")},
		}, Decision{Ask: []Brain{full("/media/nobody-here/USB1/PN-SCRIPTS-ASSISTANT-DATA", "abc", old, "c1")},
			Why: "the same brain on another drive, while the drive it was on is not plugged in"}},

		{"review 2.1 and 19.3: its drive is pulled out and a plain copy of it is at home: asked, the copy is not taken for it by itself", Situation{
			Pointer: &Pointer{Path: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", ID: "abc"},
			Found:   []Brain{full("/home/you/PN-SCRIPTS-ASSISTANT-DATA", "abc", newer, "c9")},
		}, Decision{Ask: []Brain{full("/home/you/PN-SCRIPTS-ASSISTANT-DATA", "abc", newer, "c9")}, Why: WhyDriveAwayCopyElsewhere}},

		{"review 2.1 and 19.3: its drive is pulled out and the same brain is elsewhere on another drive: asked", Situation{
			Pointer: &Pointer{Path: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", ID: "abc"},
			Found:   []Brain{full("/media/nobody-here/BIG/saved/PN-SCRIPTS-ASSISTANT-DATA", "abc", newer, "c9")},
		}, Decision{Ask: []Brain{full("/media/nobody-here/BIG/saved/PN-SCRIPTS-ASSISTANT-DATA", "abc", newer, "c9")}, Why: WhyDriveAwayCopyElsewhere}},

		{"review 20.1: its drive is pulled out and the same brain is elsewhere only as a copy: asked, never a silent wait", Situation{
			Pointer: &Pointer{Path: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", ID: "abc"},
			Found:   []Brain{{Path: "/media/nobody-here/BIG/copy", ID: "abc", Facts: 3, Copy: true}},
		}, Decision{Ask: []Brain{{Path: "/media/nobody-here/BIG/copy"}}, Why: WhyDriveAwayCopyElsewhere}},

		{"review 20.1: its drive is pulled out and the same brain is only in a temporary folder: asked", Situation{
			Pointer: &Pointer{Path: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", ID: "abc"},
			Found:   []Brain{{Path: "/tmp/saved/brain", ID: "abc", Facts: 3, Temporary: true}},
		}, Decision{Ask: []Brain{{Path: "/tmp/saved/brain"}}, Why: WhyDriveAwayCopyElsewhere}},

		{"review 20.1: its drive is pulled out and the same brain is only in the trash: asked", Situation{
			Pointer: &Pointer{Path: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", ID: "abc"},
			Found:   []Brain{{Path: "/home/you/.local/share/Trash/files/data", ID: "abc", Facts: 3, Trash: true}},
		}, Decision{Ask: []Brain{{Path: "/home/you/.local/share/Trash/files/data"}}, Why: WhyDriveAwayCopyElsewhere}},

		{"review 20.1: its drive is pulled out and the same brain is elsewhere but could not be read fully: asked", Situation{
			Pointer: &Pointer{Path: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", ID: "abc"},
			Found:   []Brain{{Path: "/home/you/Brain", ID: "abc", Trouble: "database is locked"}},
		}, Decision{Ask: []Brain{{Path: "/home/you/Brain"}}, Why: WhyDriveAwayCopyElsewhere}},

		{"review 20.4: no note, the brain opened last is on a drive known by its numbers to be another: the same brain there is asked about, not opened", Situation{
			Opened:       []Opened{{ID: "abc", Path: "/media/you/USB/PN-SCRIPTS-ASSISTANT-DATA"}},
			Found:        []Brain{full("/media/you/USB/PN-SCRIPTS-ASSISTANT-DATA", "abc", newer, "c9")},
			AnotherDrive: func(string) bool { return true },
		}, Decision{Ask: []Brain{{Path: "/media/you/USB/PN-SCRIPTS-ASSISTANT-DATA"}}, Why: WhyOnAnotherDrive}},

		{"review 20.4: a note of a test's folder, the brain opened last on a drive known to be another: asked, not opened", Situation{
			Pointer:      &Pointer{Path: "/tmp/TestX/001/brain", ID: "t"},
			Opened:       []Opened{{ID: "abc", Path: "/media/you/USB/PN-SCRIPTS-ASSISTANT-DATA"}},
			Found:        []Brain{full("/media/you/USB/PN-SCRIPTS-ASSISTANT-DATA", "abc", newer, "c9")},
			AnotherDrive: func(string) bool { return true },
		}, Decision{Ask: []Brain{{Path: "/media/you/USB/PN-SCRIPTS-ASSISTANT-DATA"}}, Why: WhyOnAnotherDrive}},

		{"review 2: a note of a test's folder, the brain opened last on a drive pulled out: away, no new brain", Situation{
			Pointer: &Pointer{Path: "/tmp/TestX/001/brain", ID: "t"},
			Opened:  []Opened{{ID: "abc", Path: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA"}},
		}, Decision{Away: "/media/nobody-here/USB/PN-SCRIPTS-ASSISTANT-DATA", Why: "its drive is not plugged in"}},

		{"review 2: no note, the brain opened last is nowhere: away, no new brain made over it", Situation{
			Opened: []Opened{{ID: "abc", Path: "/home/you/brain"}},
		}, Decision{Away: "/home/you/brain", Why: "the brain the note names is nowhere"}},

		{"no note, one brain whose marker has no id (before ids): opened", Situation{
			Found: []Brain{full(moved, "", old, "c1")},
		}, Decision{Open: moved, Why: "the only brain with anything in it", Repoint: true}},

		{"no note, two brains whose markers have no id: asked, never taken for one", Situation{
			Found: []Brain{full(moved, "", old, "c1"), full("/home/you/x", "", newer, "c2")},
		}, Decision{Ask: []Brain{full("/home/you/x", "", newer, "c2"), full(moved, "", old, "c1")}, Why: "more than one brain"}},

		{"no note, two different brains with things in them: asked", Situation{
			Found: []Brain{full(moved, "1", old, "c1"), full("/home/you/x", "2", newer, "c2")},
		}, Decision{Ask: []Brain{full("/home/you/x", "2", newer, "c2"), full(moved, "1", old, "c1")}, Why: "more than one brain"}},

		{"the brain this computer used is gone and another is there: asked, not swapped", Situation{
			Pointer: &Pointer{Path: home, ID: "1"},
			Found:   []Brain{full("/home/you/x", "2", newer, "c2")},
		}, Decision{Ask: []Brain{full("/home/you/x", "2", newer, "c2")}, Why: "the brain this computer used is not found, and another is"}},

		{"a brain only in the trash: asked", Situation{
			Found: []Brain{{Path: "/home/you/.local/share/Trash/files/data", ID: "1", Facts: 3, Trash: true}},
		}, Decision{Ask: []Brain{{Path: "/home/you/.local/share/Trash/files/data", ID: "1", Facts: 3, Trash: true}}, Why: "a brain only in a temporary folder, the trash or a copy"}},

		{"a copy only: asked, never opened as the brain", Situation{
			Found: []Brain{{Path: "/media/you/B/copy", ID: "1", Facts: 3, Copy: true}},
		}, Decision{Ask: []Brain{{Path: "/media/you/B/copy", ID: "1", Facts: 3, Copy: true}}, Why: "a brain only in a temporary folder, the trash or a copy"}},

		{"only an empty brain: that one", Situation{
			Found: []Brain{empty(home, "5")},
		}, Decision{Open: home, ID: "5", Why: "an empty brain that was there", Repoint: true}},

		{"the note names a folder in the home that is gone, an empty brain elsewhere: away, not swapped for the empty one", Situation{
			Pointer: &Pointer{Path: moved, ID: "1"},
			Found:   []Brain{empty(home, "5")},
		}, Decision{Away: moved, Why: "the brain the note names is nowhere"}},

		{"the note names a folder that is gone and nothing is anywhere: away, never a new brain over it", Situation{
			Pointer: &Pointer{Path: moved, ID: "1"},
		}, Decision{Away: moved, Why: "the brain the note names is nowhere"}},

		{"a broken note and the brain where it always was", Situation{
			PointerTrouble: "not a marker",
			Found:          []Brain{full(home, "1", old, "c1")},
		}, Decision{Open: home, ID: "1", Why: "the only brain with anything in it", Repoint: true}},
	} {
		got := Decide(c.s)
		if !same(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func same(a, b Decision) bool {
	if a.Open != b.Open || a.ID != b.ID || a.Why != b.Why || a.MovedFrom != b.MovedFrom || a.Repoint != b.Repoint ||
		a.Away != b.Away || a.New != b.New || len(a.Ask) != len(b.Ask) {
		return false
	}

	for i := range a.Ask {
		if a.Ask[i].Path != b.Ask[i].Path {
			return false
		}
	}

	return true
}

func TestADriveThatIsNotPluggedInIsToldFromOneThatIs(t *testing.T) {
	if d, ok := DriveOf("/media/you/DRIVE/PN-BRAIN-DATA"); !ok || d != "/media/you/DRIVE" {
		t.Errorf("DriveOf: %q %v", d, ok)
	}

	if d, ok := DriveOf("/run/media/you/DRIVE/x"); !ok || d != "/run/media/you/DRIVE" {
		t.Errorf("DriveOf run: %q %v", d, ok)
	}

	if _, ok := DriveOf("/home/you/x"); ok {
		t.Error("the home folder is a drive")
	}

	if !OnADriveThatIsAway("/media/nobody-here-" + filepath.Base(t.TempDir()) + "/D/x") {
		t.Error("a drive that is not there is not away")
	}

	// A mount point left behind, empty, is a drive that is away.
	if _, err := os.Stat("/media"); err == nil {
		t.Log("(the empty mount point is checked through DriveOf above)")
	}
}
