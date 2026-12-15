package paths

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/deviceid"
	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Owner 15.12.2026: „асистента трябва да намира на 100%“. The finding at
 * start, as a matrix: every kind of storage a brain is kept on, with the
 * numbers each system gives it, times everything that happens to a brain
 * between two starts. Two counts must be 0 across all of it: a brain that
 * is there and is not found ("not found"), and a brain opened by itself
 * that is not the person's (another brain, or a copy told apart from it:
 * "wrong brain"). Each case must also end the one way it should: opened
 * at its place, waited for (its drive out), or asked about, with the
 * reason.
 *
 * What a system says about storage is laid down as it would say it (see
 * deviceid's own tests for how each is read); the folders are real.
 */

// mediaKind is one kind of storage, by the numbers one system gives it.
type mediaKind struct {
	name string

	// onDrive: plugged in, under the drives folder; else in the home.
	onDrive bool
	label   string

	// dev is the storage; clone a byte copy of it on another of the same
	// kind. told: whether the clone can be told apart by its numbers.
	dev, clone deviceid.ID
	told       bool
}

func matrixKinds() []mediaKind {
	return []mediaKind{
		// Linux.
		{name: "linux usb stick with a serial", onDrive: true, label: "STICK",
			dev:   deviceid.ID{Disk: "usb-SanDisk_Cruzer_4C5300011-0:0", PartUUID: "1a2b-01", FSUUID: "6A1F-22B0", FSType: "vfat"},
			clone: deviceid.ID{Disk: "usb-SanDisk_Cruzer_99887766-0:0", PartUUID: "1a2b-01", FSUUID: "6A1F-22B0", FSType: "vfat"}, told: true},
		{name: "linux usb stick without a serial, other enclosure", onDrive: true, label: "FLASH",
			dev:   deviceid.ID{Model: "usb-JMicron_Generic", Size: "62521344", Start: "2048", PartUUID: "77-01", FSUUID: "AB-CD", FSType: "exfat"},
			clone: deviceid.ID{Model: "usb-Realtek_RTL9210", Size: "62521344", Start: "2048", PartUUID: "77-01", FSUUID: "AB-CD", FSType: "exfat"}, told: true},
		{name: "linux usb stick without a serial, same enclosure and partition", onDrive: true, label: "FLASH",
			dev:   deviceid.ID{Model: "usb-JMicron_Generic", Size: "62521344", Start: "2048", PartUUID: "77-01", FSUUID: "AB-CD", FSType: "exfat"},
			clone: deviceid.ID{Model: "usb-JMicron_Generic", Size: "62521344", Start: "2048", PartUUID: "77-01", FSUUID: "AB-CD", FSType: "exfat"}, told: false},
		{name: "linux external disk behind a bridge", onDrive: true, label: "HDD",
			dev:   deviceid.ID{Disk: "ata-ST1000LM024_S2ZWJ9JGA03761", WWN: "0x50004cf210d77520", PartUUID: "cce4-05", FSUUID: "c8fc", FSType: "ext4"},
			clone: deviceid.ID{Disk: "ata-WDC_WD10_WD-WCC6Y1", WWN: "0x50014ee2b5", PartUUID: "cce4-05", FSUUID: "c8fc", FSType: "ext4"}, told: true},
		{name: "linux sd card in a reader", onDrive: true, label: "SD",
			dev:   deviceid.ID{FSUUID: "AAAA-1111", PartUUID: "sd-01", Size: "31116288", Start: "8192", FSType: "exfat"},
			clone: deviceid.ID{FSUUID: "AAAA-1111", PartUUID: "sd-01", Size: "31116288", Start: "8192", FSType: "exfat"}, told: false},
		{name: "linux internal disk", label: "",
			dev:   deviceid.ID{Disk: "nvme-Samsung_SSD_980_S64ANS0T", WWN: "0x5002538e40a1b2c3", PartUUID: "aa-bb", FSUUID: "f00d", FSType: "ext4"},
			clone: deviceid.ID{Disk: "nvme-WD_SN770_22334455", WWN: "0x5001b448b9", PartUUID: "aa-bb", FSUUID: "f00d", FSType: "ext4"}, told: true},
		{name: "linux network share", onDrive: true, label: "nas",
			dev:   deviceid.ID{Network: true, Source: "nas.local:/export/brains", FSType: "nfs4"},
			clone: deviceid.ID{Network: true, Source: "backup.local:/export/brains", FSType: "nfs4"}, told: true},
		{name: "linux synced cloud folder", label: "",
			dev:   deviceid.ID{Network: true, Source: "dropbox:", FSType: "fuse.rclone"},
			clone: deviceid.ID{Network: true, Source: "gdrive:", FSType: "fuse.rclone"}, told: true},
		{name: "linux ram disk", onDrive: true, label: "RAM",
			dev: deviceid.ID{FSType: "tmpfs"}, clone: deviceid.ID{FSType: "tmpfs"}, told: false},

		// Windows.
		{name: "windows usb stick", onDrive: true, label: "E",
			dev:   deviceid.ID{Volume: `\\?\Volume{1b2c-3d}\`, VolumeSerial: "6A1F22B0", FSType: "exFAT"},
			clone: deviceid.ID{Volume: `\\?\Volume{9f8e-7d}\`, VolumeSerial: "6A1F22B0", FSType: "exFAT"}, told: true},
		{name: "windows clone with the same volume numbers", onDrive: true, label: "F",
			dev:   deviceid.ID{Volume: `\\?\Volume{1b2c-3d}\`, VolumeSerial: "6A1F22B0", FSType: "NTFS"},
			clone: deviceid.ID{Volume: `\\?\Volume{1b2c-3d}\`, VolumeSerial: "6A1F22B0", FSType: "NTFS"}, told: false},
		{name: "windows network share", onDrive: true, label: "Z",
			dev:   deviceid.ID{Network: true, Source: `\\server\brains`, FSType: "NTFS"},
			clone: deviceid.ID{Network: true, Source: `\\backup\brains`, FSType: "NTFS"}, told: true},

		// macOS: no numbers read (known limit).
		{name: "macos usb stick", onDrive: true, label: "Untitled",
			dev: deviceid.ID{FSType: "apfs"}, clone: deviceid.ID{FSType: "apfs"}, told: false},
	}
}

// outcome is how a start ended: opened at a place, waited for, asked
// (with why), or nothing found.
type outcome struct {
	open, away, ask string
	id, copy        string
	notFound        bool
}

func (o outcome) String() string {
	switch {
	case o.open != "":
		return "open " + o.open
	case o.away != "":
		return "away " + o.away
	case o.ask != "":
		return "ask " + o.ask
	}

	return "not found"
}

func start(t *testing.T) outcome {
	t.Helper()

	r, err := Find()

	var asked *AskError
	var away *AwayError

	switch {
	case err == nil:
		o := outcome{open: r.Path, id: r.ID}
		if id, err := store.IdentityOf(r.DatabasePath()); err == nil {
			o.copy = id.Copy
		}

		return o
	case errors.As(err, &asked):
		return outcome{ask: asked.Why}
	case errors.As(err, &away):
		return outcome{away: away.Path}
	case errors.Is(err, ErrNotFound):
		return outcome{notFound: true}
	}

	t.Fatalf("a start ended in %v", err)

	return outcome{}
}

// world is one case's computer: the home, the drives folder, the brain.
type world struct {
	t      *testing.T
	home   string
	drives string
	kind   mediaKind
	brain  Root
	copy   string

	// unplugged: drive folders left behind, empty, by a drive pulled out.
	unplugged map[string]bool
}

func newWorld(t *testing.T, kind mediaKind) *world {
	t.Helper()

	w := &world{t: t, home: machine(t), kind: kind, unplugged: map[string]bool{}}
	w.drives = filepath.Join(t.TempDir(), "drives")
	os.MkdirAll(w.drives, 0o700)
	withDrives(t, w.drives)

	// The drives are folders here: one is plugged in while its folder is
	// there, unless it is a folder a drive pulled out left behind.
	was := finder.MountedAt
	finder.MountedAt = func(dir string) bool {
		d, ok := finder.DriveOf(filepath.Join(dir, "x"))

		return ok && d == filepath.Clean(dir) && !w.unplugged[filepath.Clean(dir)]
	}
	t.Cleanup(func() { finder.MountedAt = was })

	dir := w.place(kind.label, "Brain")
	if kind.onDrive {
		// The drive's own folder is on its storage too.
		w.on(filepath.Dir(dir), kind.dev)
	}

	w.brain = withFacts(t, dir, 3)
	id := withNumbers(t, w.brain, 2, kind.dev)
	w.copy = id.Copy

	Remember(w.brain)
	opened(t, w.brain)

	return w
}

// place is a folder on the kind's storage: a drive by its label, or the
// home (Brains/ for an internal disk, Dropbox/ for a synced folder).
func (w *world) place(label string, rest ...string) string {
	base := filepath.Join(w.home, "Brains")

	switch {
	case w.kind.onDrive:
		base = filepath.Join(w.drives, label)
	case w.kind.dev.Network:
		base = filepath.Join(w.home, "Dropbox")
	}

	return filepath.Join(append([]string{base}, rest...)...)
}

// on says the storage of everything under dir is dev.
func (w *world) on(dir string, dev deviceid.ID) { onDevice(w.t, dir, dev) }

// stash takes a folder out of every place a look reaches (a drive pulled
// out), and back brings it back at to.
func (w *world) stash(dir string) string {
	away := filepath.Join(w.t.TempDir(), "pulled-out")
	if err := os.Rename(dir, away); err != nil {
		w.t.Fatal(err)
	}

	return away
}

func move(t *testing.T, from, to string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
}

// event is one thing that happens between two starts, and how the start
// after it must end.
type event struct {
	name string
	run  func(w *world) (got, want outcome)
}

func openAt(w *world, path string) outcome {
	return outcome{open: path, id: w.brain.ID, copy: w.copy}
}

/*
 * elsewhere is how a start ends when the drive came back under another
 * name or at another mount place: opened there when its storage is known
 * by numbers; asked about when it has none (a RAM disk, macOS), since a
 * spare cloned from it would be at the same place too.
 */
func elsewhere(w *world, to string) outcome {
	if w.kind.onDrive && !w.kind.dev.Strong() {
		return outcome{ask: finder.WhyOnAnotherDrive}
	}

	return openAt(w, to)
}

/*
 * otherStorage is a place on another storage than the brain's: the home
 * folder for a brain on a drive, a drive for a brain in the home; and
 * the numbers that storage is known by.
 */
func (w *world) otherStorage() (string, deviceid.ID) {
	if w.kind.dev.Volume != "" {
		// As Windows knows a volume: C: for a drive, another letter for C:.
		vol := deviceid.ID{Volume: `\\?\Volume{c0c0-01}\`, VolumeSerial: "C0C0C0C0", FSType: "NTFS"}
		if w.kind.onDrive {
			return filepath.Join(w.home, "Brains", "Brain"), vol
		}

		return filepath.Join(w.drives, "OTHER", "Brain"), vol
	}

	if w.kind.onDrive {
		return filepath.Join(w.home, "Brains", "Brain"),
			deviceid.ID{Disk: "nvme-Samsung_SSD_990_HOME0001", PartUUID: "home-02", FSUUID: "beef", FSType: "ext4"}
	}

	return filepath.Join(w.drives, "OTHER", "Brain"),
		deviceid.ID{Disk: "usb-Kingston_DT_OTHER0001-0:0", PartUUID: "0th3-01", FSUUID: "0TH3-0001", FSType: "exfat"}
}

/*
 * movedAcross is how a start ends when the brain went to another storage
 * and nothing of it is left where it was: opened there; asked about when
 * both storages are known by their numbers and differ, since a clone of
 * it on another drive has the very same numbers (the person says it
 * moved, and it is noted there).
 */
func movedAcross(w *world, to string, _ deviceid.ID) outcome {
	// The other storage is always known by numbers (otherStorage): asked
	// exactly when the brain's own storage is too.
	if w.kind.dev.Strong() {
		return outcome{ask: WhyAnotherStorage}
	}

	return openAt(w, to)
}

// copyAcross moves a brain the way a person does across storages: copied,
// then the original deleted.
func copyAcross(t *testing.T, from, to string) {
	t.Helper()

	copyTree(t, from, to)

	if err := os.RemoveAll(from); err != nil {
		t.Fatal(err)
	}
}

// moveCommand is the program's own `move` (paths.Move).
func moveCommand(w *world, from Root, to string, keep bool) {
	w.t.Helper()

	if _, err := Move(from, to, keep, nil, nil); err != nil {
		w.t.Fatal(err)
	}
}

func matrixEvents() []event {
	return []event{
		{"started", func(w *world) (outcome, outcome) {
			return start(w.t), openAt(w, w.brain.Path)
		}},
		{"woke from sleep", func(w *world) (outcome, outcome) {
			start(w.t)
			w.on(w.brain.Path, w.kind.dev)

			return start(w.t), openAt(w, w.brain.Path)
		}},
		{"note of the place lost", func(w *world) (outcome, outcome) {
			os.Remove(mustPointer(w.t))

			return start(w.t), openAt(w, w.brain.Path)
		}},
		{"note written by a test into /tmp", func(w *world) (outcome, outcome) {
			tmp := filepath.Join(w.t.TempDir(), "TestLeak", "002")
			withFacts(w.t, tmp, 0)
			asTemporary(w.t, filepath.Dir(filepath.Dir(tmp)))
			Remember(Root{Path: tmp, ID: "1796735024359773285"})

			return start(w.t), openAt(w, w.brain.Path)
		}},
		{"storage renamed", func(w *world) (outcome, outcome) {
			// A drive's label, or the brain's own folder in the home.
			to := w.place(w.kind.label+"-renamed", "Brain")
			if w.kind.onDrive {
				move(w.t, filepath.Dir(w.brain.Path), filepath.Dir(to))
			} else {
				to = filepath.Join(filepath.Dir(w.brain.Path), "Brain renamed")
				move(w.t, w.brain.Path, to)
			}

			w.on(to, w.kind.dev)

			return start(w.t), elsewhere(w, to)
		}},
		{"brain moved deeper on its storage", func(w *world) (outcome, outcome) {
			to := filepath.Join(filepath.Dir(w.brain.Path), "Old", "Kept", "Brain")
			move(w.t, w.brain.Path, to)
			w.on(to, w.kind.dev)

			return start(w.t), openAt(w, to)
		}},
		{"plugged in at another mount place", func(w *world) (outcome, outcome) {
			if !w.kind.onDrive {
				return start(w.t), openAt(w, w.brain.Path)
			}

			// /media/you/LABEL one day, /run/media/you/LABEL another, or a
			// drive letter changed: the drives folder holds it elsewhere.
			other := filepath.Join(w.t.TempDir(), "run-media")
			move(w.t, filepath.Dir(w.brain.Path), filepath.Join(other, w.kind.label))
			withDrives(w.t, w.drives+string(os.PathListSeparator)+other)

			to := filepath.Join(other, w.kind.label, "Brain")
			w.on(to, w.kind.dev)

			return start(w.t), elsewhere(w, to)
		}},
		{"pulled out", func(w *world) (outcome, outcome) {
			if !w.kind.onDrive {
				return start(w.t), openAt(w, w.brain.Path)
			}

			w.stash(filepath.Dir(w.brain.Path))

			return start(w.t), outcome{away: w.brain.Path}
		}},
		{"pulled out and put back", func(w *world) (outcome, outcome) {
			drive := filepath.Dir(w.brain.Path)
			away := w.stash(drive)
			start(w.t)
			move(w.t, away, drive)

			return start(w.t), openAt(w, w.brain.Path)
		}},
		{"two brains swapped places", func(w *world) (outcome, outcome) {
			// Another person's brain where this one was, this one elsewhere.
			mine := w.place(w.kind.label+"-2", "Brain")
			if !w.kind.onDrive {
				mine = filepath.Join(filepath.Dir(w.brain.Path), "Brain 2")
			}
			move(w.t, w.brain.Path, mine)
			w.on(mine, w.kind.dev)
			withFacts(w.t, w.brain.Path, 5)

			return start(w.t), openAt(w, mine)
		}},
		{"a clone where the brain was, the brain away", func(w *world) (outcome, outcome) {
			clone := filepath.Join(w.t.TempDir(), "clone")
			twinOf(w.t, w.brain.Path, clone)
			away := w.stash(w.brain.Path)
			move(w.t, clone, w.brain.Path)
			w.on(w.brain.Path, w.kind.clone)

			if w.kind.told {
				return start(w.t), outcome{ask: WhyAnotherStorage}
			}

			/*
			 * Not told apart by any number: the clone holds what the
			 * brain held, so it is opened and nothing is lost. Written on
			 * (a generation further), and then the brain itself is back:
			 * it is the older one now, and is asked about, never opened
			 * or written by itself (owner 15.12.2026).
			 */
			got := start(w.t)
			if got.String() != openAt(w, w.brain.Path).String() {
				return got, openAt(w, w.brain.Path)
			}

			cloned, _ := read(w.brain.Path)
			opened(w.t, cloned)
			id := withNumbers(w.t, cloned, 3, w.kind.clone)
			NoteWritten(w.brain.ID, id, w.brain.Path)

			os.RemoveAll(w.brain.Path)
			move(w.t, away, w.brain.Path)
			w.on(w.brain.Path, w.kind.dev)

			return start(w.t), outcome{ask: WhyOlder}
		}},
		{"a clone plugged in beside the brain", func(w *world) (outcome, outcome) {
			// On another drive of the kind, or for a brain in the home a
			// drive plugged in that holds its clone.
			twin := filepath.Join(w.drives, "CLONE", "Brain")
			twinOf(w.t, w.brain.Path, twin)

			// As far as the brain: its backup, the brain opened
			// (coordinator 15.12.2026). Written further since: asked.
			if got := start(w.t); got.String() != openAt(w, w.brain.Path).String() {
				return got, openAt(w, w.brain.Path)
			}

			tr, _ := read(twin)
			withNumbers(w.t, tr, w.generation()+1, w.kind.clone)

			return start(w.t), outcome{ask: WhyTwin}
		}},
		{"pulled out, its empty folder left behind", func(w *world) (outcome, outcome) {
			if !w.kind.onDrive {
				return start(w.t), openAt(w, w.brain.Path)
			}

			drive := filepath.Dir(w.brain.Path)
			w.stash(drive)
			os.MkdirAll(drive, 0o700)
			w.unplugged[drive] = true

			return start(w.t), outcome{away: w.brain.Path}
		}},
		{"pulled out, another empty stick with its name put in, a copy elsewhere", func(w *world) (outcome, outcome) {
			want := w.anotherStickInItsPlace(false)

			return start(w.t), want
		}},
		{"pulled out, another stick with its name and other things put in, a copy elsewhere", func(w *world) (outcome, outcome) {
			want := w.anotherStickInItsPlace(true)

			return start(w.t), want
		}},
		{"moved to another storage by copying, the original deleted", func(w *world) (outcome, outcome) {
			// Soak 12h-2: the drive it was on stays plugged in, empty.
			to, dev := w.otherStorage()
			w.on(to, dev)
			copyAcross(w.t, w.brain.Path, to)

			return start(w.t), movedAcross(w, to, dev)
		}},
		{"moved to another storage by copying and back", func(w *world) (outcome, outcome) {
			to, dev := w.otherStorage()
			w.on(to, dev)
			copyAcross(w.t, w.brain.Path, to)

			if got, want := start(w.t), movedAcross(w, to, dev); got.String() != want.String() {
				return got, want
			}

			copyAcross(w.t, to, w.brain.Path)
			w.on(w.brain.Path, w.kind.dev)

			return start(w.t), openAt(w, w.brain.Path)
		}},
		{"moved by its own move command to another storage", func(w *world) (outcome, outcome) {
			to, dev := w.otherStorage()
			w.on(to, dev)
			moveCommand(w, w.brain, to, false)

			return start(w.t), openAt(w, to)
		}},
		{"moved by its own move command, the original kept", func(w *world) (outcome, outcome) {
			to, dev := w.otherStorage()
			w.on(to, dev)
			moveCommand(w, w.brain, to, true)

			return start(w.t), openAt(w, to)
		}},
		{"moved by its own move command to another storage and back", func(w *world) (outcome, outcome) {
			to, dev := w.otherStorage()
			w.on(to, dev)
			moveCommand(w, w.brain, to, false)

			if got := start(w.t); got.String() != openAt(w, to).String() {
				return got, openAt(w, to)
			}

			there, err := read(to)
			if err != nil {
				w.t.Fatal(err)
			}

			moveCommand(w, there, w.brain.Path, false)

			return start(w.t), openAt(w, w.brain.Path)
		}},
	}
}

/*
 * running is how the look every few seconds of a running program ends
 * (the brain's drivewatch): the numbers at the brain's place checked
 * (CheckAt) and the twins the index knows (Twins). Opened again, or held
 * back and asked about.
 */
func running(w *world) outcome {
	if twins := TwinsAhead(w.brain.ID, w.copy, w.brain.Path); len(twins) > 0 {
		return outcome{ask: WhyTwin}
	}

	if v := CheckAt(w.brain.ID, w.brain.Path); !v.OK {
		return outcome{ask: v.Why}
	}

	o := outcome{open: w.brain.Path}
	if r, err := read(w.brain.Path); err == nil {
		o.id = r.ID
	}

	if id, err := store.IdentityOf(filepath.Join(w.brain.Path, "brain.sqlite")); err == nil {
		o.copy = id.Copy
	}

	return o
}

func runningEvents() []event {
	return []event{
		{"while running: pulled out and put back", func(w *world) (outcome, outcome) {
			away := w.stash(w.brain.Path)
			move(w.t, away, w.brain.Path)

			return running(w), openAt(w, w.brain.Path)
		}},
		{"while running: a clone put in at its place", func(w *world) (outcome, outcome) {
			clone := filepath.Join(w.t.TempDir(), "clone")
			twinOf(w.t, w.brain.Path, clone)
			away := w.stash(w.brain.Path)
			move(w.t, clone, w.brain.Path)
			w.on(w.brain.Path, w.kind.clone)

			if w.kind.told {
				return running(w), outcome{ask: WhyAnotherStorage}
			}

			// Not told apart: the same content, taken for it. Written on,
			// and the brain itself back: the older one, held back.
			got := running(w)
			if got.String() != openAt(w, w.brain.Path).String() {
				return got, openAt(w, w.brain.Path)
			}

			cloned, _ := read(w.brain.Path)
			id := withNumbers(w.t, cloned, 3, w.kind.clone)
			NoteWritten(w.brain.ID, id, w.brain.Path)

			os.RemoveAll(w.brain.Path)
			move(w.t, away, w.brain.Path)
			w.on(w.brain.Path, w.kind.dev)

			return running(w), outcome{ask: WhyOlder}
		}},
		{"while running: a clone plugged in beside it", func(w *world) (outcome, outcome) {
			twin := filepath.Join(w.drives, "CLONE", "Brain")
			twinOf(w.t, w.brain.Path, twin)

			// The drive watch notes what a drive plugged in holds.
			if err := finder.UpdateIndex(func(ix *finder.Index) { ix.Note(finder.Brain{Path: twin, ID: w.brain.ID}) }); err != nil {
				w.t.Fatal(err)
			}

			// As far as the brain: a backup, the brain goes on. Written
			// further since: the brain is held back and asked about.
			if got := running(w); got.String() != openAt(w, w.brain.Path).String() {
				return got, openAt(w, w.brain.Path)
			}

			tr, _ := read(twin)
			withNumbers(w.t, tr, w.generation()+1, w.kind.clone)

			return running(w), outcome{ask: WhyTwin}
		}},
		{"while running: pulled out, another empty stick with its name put in, a copy elsewhere", func(w *world) (outcome, outcome) {
			return w.whileRunningAnotherStick(false)
		}},
		{"while running: pulled out, another stick with its name and other things put in, a copy elsewhere", func(w *world) (outcome, outcome) {
			return w.whileRunningAnotherStick(true)
		}},
		{"while running: moved to another storage by copying", func(w *world) (outcome, outcome) {
			to, dev := w.otherStorage()
			w.on(to, dev)

			return followed(w, w.brain.Path, to), movedAcross(w, to, dev)
		}},
		{"while running: moved to another storage by copying and back", func(w *world) (outcome, outcome) {
			to, dev := w.otherStorage()
			w.on(to, dev)

			if got, want := followed(w, w.brain.Path, to), movedAcross(w, to, dev); got.String() != want.String() {
				return got, want
			}

			w.on(w.brain.Path, w.kind.dev)

			return followed(w, to, w.brain.Path), openAt(w, w.brain.Path)
		}},
	}
}

// otherStick is another stick of no relation to the brain's.
var otherStick = deviceid.ID{Disk: "usb-Verbatim_Store_7777AAAA-0:0", PartUUID: "7777-01", FSUUID: "7777-0001", FSType: "vfat"}

/*
 * swapSticks pulls the brain's drive out, leaving a byte copy of the
 * brain in the home folder (at its generation), and puts another stick
 * with the same name in its place: empty, or holding other things.
 * Returns the copy's place.
 */
func (w *world) swapSticks(full bool) string {
	w.t.Helper()

	cp := filepath.Join(w.home, "Documents", "Brain")
	copyTree(w.t, w.brain.Path, cp)
	w.on(cp, deviceid.ID{Disk: "nvme-Samsung_SSD_990_HOME0001", PartUUID: "home-02", FSUUID: "beef", FSType: "ext4"})

	drive := filepath.Dir(w.brain.Path)
	w.stash(drive)
	os.MkdirAll(drive, 0o700)
	other := otherStick
	if w.kind.dev.Volume != "" {
		// As Windows knows a volume.
		other = deviceid.ID{Volume: `\\?\Volume{7777-aa}\`, VolumeSerial: "7777AAAA", FSType: "exFAT"}
	}

	w.on(drive, other)

	if full {
		os.WriteFile(filepath.Join(drive, "holiday.jpg"), []byte("photo"), 0o600)
	}

	return cp
}

/*
 * anotherStickInItsPlace (review 17.2, owner 15.12.2026: unique numbers
 * for everything): another stick with the brain's drive's name is not
 * its drive. Known apart by numbers, the brain is waited for and the
 * copy never opened by itself. Where the brain's storage has no number
 * (a RAM disk, macOS) nothing tells them apart: the copy holds the
 * brain at its generation and is opened (nothing is lost, and the brain
 * back later is the older copy, asked about).
 */
func (w *world) anotherStickInItsPlace(full bool) outcome {
	if !w.kind.onDrive {
		return openAt(w, w.brain.Path)
	}

	cp := w.swapSticks(full)

	// Never waited for in silence while the same brain is elsewhere
	// (coordinator, review 19.3): asked.
	if w.kind.dev.Strong() {
		return outcome{ask: finder.WhyDriveAwayCopyElsewhere}
	}

	return openAt(w, cp)
}

func (w *world) whileRunningAnotherStick(full bool) (outcome, outcome) {
	if !w.kind.onDrive {
		return running(w), openAt(w, w.brain.Path)
	}

	var told [][2]string

	from := w.brain.Path
	watch := &finder.Watch{
		Open:         func() (string, string) { return from, w.brain.ID },
		Keys:         KeyFor,
		AnotherDrive: func(path string) bool { return AnotherDriveAt(w.brain.ID, path) },
		Changes:      finder.Changes{BrainGone: func(a, b string) { told = append(told, [2]string{a, b}) }},
	}
	watch.Refresh(context.Background())

	cp := w.swapSticks(full)
	watch.Refresh(context.Background())

	got := outcome{away: from}
	if len(told) == 1 && told[0][1] != "" {
		got = outcome{open: told[0][1], id: w.brain.ID, copy: w.copy}
	}

	if w.kind.dev.Strong() {
		return got, outcome{away: from}
	}

	return got, openAt(w, cp)
}

/*
 * followed is a running program's watch (finder.Watch) while the brain
 * open at from is copied to to and deleted where it was, and the start
 * that follows it (brain.brainGone: the note written, the program
 * started again on it). Not followed, it ends waiting for the place it
 * was.
 */
func followed(w *world, from, to string) outcome {
	w.t.Helper()

	var told [][2]string

	watch := &finder.Watch{
		Open:         func() (string, string) { return from, w.brain.ID },
		Keys:         KeyFor,
		AnotherDrive: func(path string) bool { return AnotherDriveAt(w.brain.ID, path) },
		Changes:      finder.Changes{BrainGone: func(a, b string) { told = append(told, [2]string{a, b}) }},
	}
	watch.Refresh(context.Background())

	copyAcross(w.t, from, to)
	watch.Refresh(context.Background())

	if len(told) != 1 || told[0] != [2]string{from, to} {
		return outcome{away: from}
	}

	// What brain.brainGone writes (proved there: brain/finding_test.go).
	Remember(Root{Path: to, ID: w.brain.ID})

	return start(w.t)
}

func mustPointer(t *testing.T) string {
	t.Helper()

	p, err := pointerFile()
	if err != nil {
		t.Fatal(err)
	}

	return p
}

func TestFindingIsWholeAcrossStorageEventsAndSystems(t *testing.T) {
	notFound, wrongBrain, wrongWay := 0, 0, 0

	var lines []string

	for _, kind := range matrixKinds() {
		for _, ev := range append(matrixEvents(), runningEvents()...) {
			name := kind.name + " / " + ev.name

			t.Run(strings.ReplaceAll(name, "/", "-"), func(t *testing.T) {
				// Every case is a case: one that cannot be laid out fails.
				t.Cleanup(func() {
					if t.Skipped() {
						t.Errorf("%s was not run", name)
					}
				})

				w := newWorld(t, kind)
				got, want := ev.run(w)

				if want.open != "" && got.open == "" && got.ask == "" && got.away == "" {
					notFound++
				}

				if want.open != "" && got.away != "" {
					notFound++
				}

				if got.open != "" && (got.id != w.brain.ID || got.copy != want.copy || (want.open == "" && want.ask != "")) {
					wrongBrain++
				}

				if got.String() != want.String() {
					wrongWay++
					t.Errorf("%s: %s, want %s", name, got, want)
				}

				lines = append(lines, fmt.Sprintf("%-70s %s", name, strings.ReplaceAll(got.String(), w.home, "~")))
			})
		}
	}

	sort.Strings(lines)

	t.Logf("%d cases\n%s", len(lines), strings.Join(lines, "\n"))
	t.Logf("not found %d, wrong brain %d, ended another way %d", notFound, wrongBrain, wrongWay)

	if notFound != 0 || wrongBrain != 0 {
		t.Errorf("must be 0: not found %d, wrong brain %d", notFound, wrongBrain)
	}
}

// generation is how far the brain at its place is written.
func (w *world) generation() int64 {
	id, err := store.IdentityOf(filepath.Join(w.brain.Path, "brain.sqlite"))
	if err != nil {
		w.t.Fatal(err)
	}

	return id.Generation
}
