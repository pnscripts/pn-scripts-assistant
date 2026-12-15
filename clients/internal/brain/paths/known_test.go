package paths

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/deviceid"
	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/store"
)

var (
	stick  = deviceid.ID{Disk: "usb-SanDisk_4C53", PartUUID: "1a2b-01", FSUUID: "6A1F-22B0"}
	clone  = deviceid.ID{Disk: "usb-Kingston_9988", PartUUID: "1a2b-01", FSUUID: "6A1F-22B0"}
	tmpfs  = deviceid.ID{FSType: "tmpfs"}
	brainA = "1789046639778292339"
)

/*
 * Owner 14.12.2026: a brain is opened only when its numbers all match
 * what this computer knows of it: the brain's, the copy's, the storage's
 * and how far it was written. Otherwise the person is asked.
 */
func TestABrainIsOpenedOnlyWhenEveryNumberMatches(t *testing.T) {
	machine(t)

	// Never seen: nothing to compare, opened (and noted).
	if v := CheckKnown(brainA, store.Identity{Copy: "c1", Generation: 3}, stick); !v.OK {
		t.Fatalf("a brain never seen was refused: %s", v.Why)
	}

	if err := RecordKnown(brainA, store.Identity{Copy: "c1", Generation: 5}, stick, "/media/u/STICK/Brain"); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		id   store.Identity
		dev  deviceid.ID
		ok   bool
		why  string
	}{
		{"the same stick, renamed or re-plugged, written further", store.Identity{Copy: "c1", Generation: 6}, stick, true, ""},
		{"the same stick, as far as noted", store.Identity{Copy: "c1", Generation: 5}, stick, true, ""},
		{"a clone on another stick", store.Identity{Copy: "c1", Generation: 5}, clone, false, WhyAnotherStorage},
		{"an older copy on the same stick (restored)", store.Identity{Copy: "c1", Generation: 4}, stick, false, WhyOlder},
		{"an older copy where the storage says nothing", store.Identity{Copy: "c1", Generation: 2}, tmpfs, false, WhyOlder},
		{"the same copy where the storage says nothing", store.Identity{Copy: "c1", Generation: 5}, tmpfs, true, ""},
		{"another copy of the brain, never seen", store.Identity{Copy: "c2", Generation: 1}, clone, true, ""},
	}

	for _, c := range cases {
		v := CheckKnown(brainA, c.id, c.dev)
		if v.OK != c.ok || v.Why != c.why {
			t.Errorf("%s: %+v, want ok %v why %q", c.name, v, c.ok, c.why)
		}
	}

	// The record never goes back: a lower generation noted later is not.
	if err := RecordKnown(brainA, store.Identity{Copy: "c1", Generation: 2}, stick, "/x"); err != nil {
		t.Fatal(err)
	}

	if v := CheckKnown(brainA, store.Identity{Copy: "c1", Generation: 4}, stick); v.OK {
		t.Error("the confirmed generation went back")
	}
}

// A brain from before the numbers (no copy number yet) or without an id
// is not refused for having none.
func TestABrainWithoutNumbersIsNotRefused(t *testing.T) {
	machine(t)

	if v := CheckKnown("", store.Identity{}, stick); !v.OK {
		t.Error(v.Why)
	}

	if v := CheckKnown(brainA, store.Identity{}, stick); !v.OK {
		t.Error(v.Why)
	}
}

// withNumbers gives the brain at r its copy number and a generation, and
// says it is on dev for this test.
func withNumbers(t *testing.T, r Root, gen int64, dev deviceid.ID) store.Identity {
	t.Helper()

	db, err := store.Open(r.DatabasePath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	id, err := db.Identity()
	if err != nil {
		t.Fatal(err)
	}

	for id.Generation < gen {
		if _, err := db.SQL().Exec(`INSERT INTO brain_identity (name, value) VALUES ('generation', '1')
			ON CONFLICT(name) DO UPDATE SET value = CAST(value AS INTEGER) + 1`); err != nil {
			t.Fatal(err)
		}

		id.Generation++
	}

	if _, err := db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}

	onDevice(t, r.Path, dev)

	return id
}

// onDevice says the storage of every folder under dir is dev.
func onDevice(t *testing.T, dir string, dev deviceid.ID) {
	t.Helper()

	was := deviceOf
	deviceOf = func(p string) deviceid.ID {
		if p == dir || strings.HasPrefix(p, dir+string(filepath.Separator)) {
			return dev
		}

		return was(p)
	}

	t.Cleanup(func() { deviceOf = was })
}

/*
 * At start: the note names the brain, and a clone of its drive (or the
 * brain restored from an older copy) is at the place. Never opened by
 * itself: the person is asked, with that brain listed. Chosen, it opens:
 * a clone as a copy of its own (a new copy number once opened), an older
 * copy as the brain from now on.
 */
func TestAtStartAStorageOrAGenerationThatDisagreesIsAsked(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 3)
	Remember(r)

	id := withNumbers(t, r, 5, stick)
	if err := RecordKnown(r.ID, id, stick, dir); err != nil {
		t.Fatal(err)
	}

	if got, err := Find(); err != nil || got.Path != dir {
		t.Fatalf("the brain as noted: %v %v", got.Path, err)
	}

	// Its clone is what is at the place now.
	onDevice(t, dir, clone)

	_, err := Find()

	var asked *AskError
	if !errors.As(err, &asked) || asked.Why != WhyAnotherStorage || len(asked.Brains) != 1 || asked.Brains[0].Path != dir {
		t.Fatalf("a clone at the place: %v", err)
	}

	// The person chooses it: it opens, as a copy of its own.
	if _, err := Choose(dir); err != nil {
		t.Fatal(err)
	}

	if got, err := Find(); err != nil || got.Path != dir {
		t.Fatalf("chosen, it does not open: %v", err)
	}

	if !TakeNewCopy(dir, id.Copy) {
		t.Error("a clone chosen is not given a copy number of its own")
	}

	if TakeNewCopy(dir, id.Copy) {
		t.Error("the new copy number is given twice")
	}
}

func TestAtStartAnOlderCopyIsAskedAndChosenItIsTheBrain(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 3)
	Remember(r)

	id := withNumbers(t, r, 2, stick)

	// This computer saw it written further than what is there now.
	if err := RecordKnown(r.ID, store.Identity{Copy: id.Copy, Generation: 7}, stick, dir); err != nil {
		t.Fatal(err)
	}

	var asked *AskError
	if _, err := Find(); !errors.As(err, &asked) || asked.Why != WhyOlder {
		t.Fatalf("an older copy at the place: %v", err)
	}

	if _, err := Choose(dir); err != nil {
		t.Fatal(err)
	}

	if _, err := Find(); err != nil {
		t.Fatalf("chosen, the older copy does not open: %v", err)
	}

	if TakeNewCopy(dir, id.Copy) {
		t.Error("an older copy chosen as the brain was given a new copy number")
	}
}

/*
 * The record is written by more than one process (the running program,
 * `where`, the program started again): two writing at once must not lose
 * what the other wrote. Two processes each note twenty copies at the same
 * time; all forty are there after.
 */
func TestTwoProcessesNotingAtOnceLoseNothing(t *testing.T) {
	if os.Getenv("PN_KNOWN_WRITER") != "" {
		for i := 0; i < 20; i++ {
			c := fmt.Sprintf("%s-%02d", os.Getenv("PN_KNOWN_WRITER"), i)
			if err := RecordKnown(brainA, store.Identity{Copy: c, Generation: 1}, stick, "/x"); err != nil {
				t.Fatal(err)
			}
		}

		return
	}

	machine(t)

	var cmds []*exec.Cmd

	for _, w := range []string{"a", "b"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTwoProcessesNotingAtOnceLoseNothing$", "-test.count=1")
		cmd.Env = append(os.Environ(), "PN_KNOWN_WRITER="+w)

		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}

		cmds = append(cmds, cmd)
	}

	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}

	if n := len(readKnown()); n != 40 {
		t.Errorf("%d copies noted, want 40", n)
	}
}

/*
 * Review 6.3: a clone kept as a copy of its own waits for its new number.
 * Opened carrying another number than the one waited for (the new one
 * reached the brain, the note of it did not), the wait was never cleared,
 * and any later clone at that place carrying the old number came in
 * without asking. Once the brain at that place is opened, the wait is over.
 */
func TestAWaitForANewCopyNumberEndsWhenTheBrainIsOpened(t *testing.T) {
	machine(t)

	dir := native("/media/u/STICK/Brain")

	if err := changeBook(func(b *knownBook) bool { b.NewCopy[dir] = "old"; return true }); err != nil {
		t.Fatal(err)
	}

	NoteOpened(Root{Path: dir, ID: brainA},
		func() (store.Identity, error) { return store.Identity{Copy: "new", Generation: 1}, nil },
		func() error { t.Error("a new number given to a brain that already has one"); return nil })

	if _, waiting := readBook().NewCopy[dir]; waiting {
		t.Error("the wait for a new copy number outlived the opening")
	}
}

// Review 7.2: the person answers at the next start (the ask window), and
// the brain opens: what was told about holding that drive back is
// forgotten, so another time it is told again.
func TestOpeningABrainForgetsWhatWasToldAboutHoldingItBack(t *testing.T) {
	machine(t)

	dir := "/media/u/STICK/Brain"
	key := "ask\x00" + dir + "\x00" + WhyOlder

	_ = finder.UpdateIndex(func(ix *finder.Index) { ix.WasTold(key) })

	NoteOpened(Root{Path: dir, ID: brainA},
		func() (store.Identity, error) { return store.Identity{Copy: "c1", Generation: 1}, nil },
		func() error { return nil })

	told := true
	_ = finder.UpdateIndex(func(ix *finder.Index) { told = ix.WasTold(key) })

	if told {
		t.Error("what was told about holding the drive back outlived the brain's opening")
	}
}
