package paths

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/deviceid"
	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * What this computer knows of each copy of each brain (owner 14.12.2026:
 * „Всичко трябва да има уникален номер“): the storage it was last opened
 * on, by that storage's own numbers (deviceid), and the newest generation
 * seen written onto it. A brain is opened only when what is at the place
 * agrees; a clone of its drive (the same brain and copy numbers on another
 * storage) or a copy restored from earlier (behind the generation) is asked
 * about, never opened or written by itself.
 */

// The reasons a brain is not opened by itself.
const (
	WhyAnotherStorage = "another-storage"
	WhyOlder          = "older-copy"
)

// Verdict is whether a brain may be opened, and why not.
type Verdict struct {
	OK  bool
	Why string
}

// Known is one copy of one brain as this computer last saw it.
type Known struct {
	Brain      string    `json:"brain"`
	Copy       string    `json:"copy"`
	Device     string    `json:"device,omitempty"`
	Generation int64     `json:"generation"`
	Path       string    `json:"path"`
	Seen       time.Time `json:"seen"`
}

// knownBook is the file: every copy known, and the clones a person chose
// to keep, waiting to be given a copy number of their own (place -> the
// copy number they carry).
type knownBook struct {
	Brains  map[string]Known  `json:"brains"`
	NewCopy map[string]string `json:"new_copy,omitempty"`

	// NewCopySince is when each wait in NewCopy began: a wait for a place
	// not seen again is let go after KeepNotes (review 10.3).
	NewCopySince map[string]time.Time `json:"new_copy_since,omitempty"`
}

var (
	knownMu sync.Mutex

	// deviceOf is the storage a folder is on (a test says which).
	deviceOf = deviceid.Of
)

func knownFile() string { return filepath.Join(MachineFolder(), "known-brains.json") }

func readBook() knownBook {
	book := knownBook{}

	if raw, err := os.ReadFile(knownFile()); err == nil {
		_ = json.Unmarshal(raw, &book)
	}

	if book.Brains == nil {
		book.Brains = map[string]Known{}
	}

	if book.NewCopy == nil {
		book.NewCopy = map[string]string{}
	}

	return book
}

func readKnown() map[string]Known { return readBook().Brains }

/*
 * changeBook reads the record, lets change alter it, and writes it back
 * when change says so: under this process's lock and the file's own lock,
 * so the running program, `where` and a program started again never lose
 * what another wrote.
 */
func changeBook(change func(*knownBook) bool) error {
	knownMu.Lock()
	defer knownMu.Unlock()

	return finder.WithFileLock(knownFile(), func() error {
		book := readBook()
		changed := change(&book)

		changed = letGoOfWaits(&book, time.Now()) || changed

		if !changed {
			return nil
		}

		return writeBook(book)
	})
}

/*
 * letGoOfWaits keeps NewCopySince beside NewCopy and lets go of a wait
 * whose folder is there and holds no brain any more (a backup emptied),
 * or that began more than KeepNotes ago (review 10.3). A place not there
 * at all is kept until then: its drive may only be taken out, and the
 * person's answer is not lost with it.
 */
func letGoOfWaits(book *knownBook, now time.Time) bool {
	changed := false

	if book.NewCopySince == nil {
		book.NewCopySince = map[string]time.Time{}
	}

	for at := range book.NewCopy {
		since, ok := book.NewCopySince[at]
		if !ok {
			book.NewCopySince[at], since, changed = now, now, true
		}

		// An empty folder may be where a drive is mounted while it is out
		// (/mnt/stick): kept like a place not there.
		emptied := false
		if entries, err := os.ReadDir(at); err == nil && len(entries) > 0 {
			_, err := os.Lstat(filepath.Join(at, Marker))
			emptied = errors.Is(err, fs.ErrNotExist)
		}

		if emptied || now.Sub(since) > KeepNotes {
			delete(book.NewCopy, at)
			delete(book.NewCopySince, at)

			changed = true
		}
	}

	for at := range book.NewCopySince {
		if _, ok := book.NewCopy[at]; !ok {
			delete(book.NewCopySince, at)

			changed = true
		}
	}

	return changed
}

func writeBook(book knownBook) error {
	raw, err := json.MarshalIndent(book, "", "  ")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(knownFile()), 0o700); err != nil {
		return err
	}

	return finder.WriteFileAtomic(knownFile(), raw, 0o600)
}

// CheckKnown says whether the brain whose numbers are id, on the storage
// dev, may be opened as what this computer knows of it.
func CheckKnown(brain string, id store.Identity, dev deviceid.ID) Verdict {
	return checkKnown(brain, id, dev, "")
}

/*
 * checkKnown is CheckKnown with the storage the brain's own marker names
 * (marked): compared when this computer has no record of the copy, so a
 * clone of its drive is told apart on a computer that never saw it.
 */
func checkKnown(brain string, id store.Identity, dev deviceid.ID, marked string) Verdict {
	if brain == "" || id.Copy == "" {
		return Verdict{OK: true}
	}

	knownMu.Lock()
	k, ok := readKnown()[brain+"/"+id.Copy]
	knownMu.Unlock()

	if !ok {
		if same, known := deviceid.Same(deviceid.Parse(marked), dev); known && !same {
			return Verdict{Why: WhyAnotherStorage}
		}

		return Verdict{OK: true}
	}

	if same, known := deviceid.Same(deviceid.Parse(k.Device), dev); known && !same {
		return Verdict{Why: WhyAnotherStorage}
	}

	if id.Generation < k.Generation {
		return Verdict{Why: WhyOlder}
	}

	return Verdict{OK: true}
}

/*
 * RecordKnown notes a copy as opened on dev at path, written as far as
 * id.Generation. The storage is noted only when it is strongly known, and
 * the generation never goes back. Written whole and atomically.
 */
func RecordKnown(brain string, id store.Identity, dev deviceid.ID, path string) error {
	if brain == "" || id.Copy == "" {
		return nil
	}

	return changeBook(func(book *knownBook) bool {
		key := brain + "/" + id.Copy
		k := book.Brains[key]

		k.Brain, k.Copy, k.Path, k.Seen = brain, id.Copy, path, time.Now().UTC()

		if dev.Strong() {
			k.Device = dev.String()
		}

		if id.Generation > k.Generation {
			k.Generation = id.Generation
		}

		book.Brains[key] = k

		return true
	})
}

/*
 * numbersAgree is the check before a brain found at start is opened: its
 * numbers against what this computer knows of it. Disagreeing, the person
 * is asked, with this brain listed; it is opened once they choose it.
 */
func numbersAgree(r Root) error {
	if r.Borrowed {
		return nil
	}

	id, err := store.IdentityOf(r.DatabasePath())
	if err != nil {
		// A brain not written yet, or one that cannot be read in place:
		// the open says what is wrong with it.
		return nil
	}

	v := checkKnown(r.ID, id, deviceOf(r.Path), r.Device)

	knownMu.Lock()
	waiting := readBook().NewCopy[filepath.Clean(r.Path)] == id.Copy
	knownMu.Unlock()

	if waiting {
		return nil
	}

	/*
	 * Another place with the very same numbers is there too: neither is
	 * opened by itself, both are listed (coordinator 14.12.2026 (a)).
	 */
	if twins := Twins(r.ID, id.Copy, r.Path, true); len(twins) > 0 {
		brains := []finder.Brain{finder.Inspect(r.Path, KeyFor)}

		for _, at := range twins {
			brains = append(brains, finder.Inspect(at, KeyFor))
		}

		for i := range brains {
			brains[i].Trouble = ""
		}

		return &AskError{Brains: brains, Why: WhyTwin}
	}

	if v.OK {
		return nil
	}

	// Its numbers were read, so it can be chosen whatever else a look in
	// place could not read (review 6.6): the person must be able to pick
	// their own brain, not only start again. Safe only because this is
	// reached after read(r) and IdentityOf succeeded above: the marker and
	// the database both open in place (review 7.5). Keep that order.
	br := finder.Inspect(r.Path, KeyFor)
	br.Trouble = ""

	return &AskError{Brains: []finder.Brain{br}, Why: v.Why}
}

/*
 * acceptAt takes the person's choice of the brain at dir as what this
 * computer knows. An older copy chosen is the brain from now on (its
 * generation noted as it is). A copy on another storage is a clone when
 * the storage last noted still holds that copy (it is given a number of
 * its own once opened, TakeNewCopy); when it does not, the brain moved
 * there and is noted there.
 */
func acceptAt(dir string) {
	r, err := read(dir)
	if err != nil {
		return
	}

	id, err := store.IdentityOf(r.DatabasePath())
	if err != nil || id.Copy == "" || r.ID == "" {
		return
	}

	dev := deviceOf(dir)

	/*
	 * Chosen among places with the very same numbers: the one chosen keeps
	 * them and is what this computer knows of the brain; every other one is
	 * given a copy number of its own when it is opened (TakeNewCopy), so the
	 * two are never alike again. Not written now: it may be on a drive that
	 * is not to be written at all.
	 */
	if twins := Twins(r.ID, id.Copy, dir, true); len(twins) > 0 {
		_ = changeBook(func(book *knownBook) bool {
			for _, at := range twins {
				book.NewCopy[at] = id.Copy
			}

			delete(book.NewCopy, filepath.Clean(dir))

			key := r.ID + "/" + id.Copy
			k := book.Brains[key]
			k.Brain, k.Copy, k.Path, k.Seen = r.ID, id.Copy, dir, time.Now().UTC()
			k.Device = ""

			if dev.Strong() {
				k.Device = dev.String()
			}

			if id.Generation > k.Generation {
				k.Generation = id.Generation
			}

			book.Brains[key] = k

			return true
		})

		return
	}

	v := checkKnown(r.ID, id, dev, r.Device)
	if v.OK {
		return
	}

	_ = changeBook(func(book *knownBook) bool {
		key := r.ID + "/" + id.Copy
		k := book.Brains[key]

		if v.Why == WhyAnotherStorage && k.Path != "" && filepath.Clean(k.Path) != filepath.Clean(dir) {
			if there, err := store.IdentityOf(filepath.Join(k.Path, "brain.sqlite")); err == nil && there.Copy == id.Copy {
				if same, known := deviceid.Same(deviceid.Parse(k.Device), deviceOf(k.Path)); same && known {
					book.NewCopy[filepath.Clean(dir)] = id.Copy

					return true
				}
			}
		}

		// A clone at the very place the brain was (its drive out, the
		// clone in under the same name): the brain's drive cannot be
		// looked at, so the clone is kept as a copy of its own, never as
		// the brain.
		if v.Why == WhyAnotherStorage && filepath.Clean(k.Path) == filepath.Clean(dir) {
			book.NewCopy[filepath.Clean(dir)] = id.Copy

			return true
		}

		k.Brain, k.Copy, k.Path, k.Seen = r.ID, id.Copy, dir, time.Now().UTC()
		k.Device, k.Generation = "", id.Generation

		if dev.Strong() {
			k.Device = dev.String()
		}

		book.Brains[key] = k

		return true
	})
}

// TakeNewCopy reports, once, whether the brain at dir (carrying the copy
// number copy) was chosen as a copy of its own and is to be given a new
// copy number now that it is open.
func TakeNewCopy(dir, copy string) bool {
	taken := false

	// The wait ends whenever the brain at dir is opened, whatever number
	// it carries (review 6.3): left, it would let a later clone in.
	err := changeBook(func(book *knownBook) bool {
		waited, ok := book.NewCopy[filepath.Clean(dir)]
		if !ok {
			return false
		}

		delete(book.NewCopy, filepath.Clean(dir))
		taken = copy != "" && waited == copy

		return true
	})

	return taken && err == nil
}

/*
 * NoteOpened is called once a brain is open: a clone the person chose as
 * a copy of its own is given its own copy number (newCopy, the brain's
 * NewCopy), and the brain's numbers on the storage it is on are noted.
 */
func NoteOpened(r Root, identity func() (store.Identity, error), newCopy func() error) {
	if r.Borrowed || r.ID == "" {
		return
	}

	id, err := identity()
	if err != nil {
		return
	}

	if TakeNewCopy(r.Path, id.Copy) {
		if newCopy() != nil {
			return
		}

		if id, err = identity(); err != nil {
			return
		}
	}

	dev := deviceOf(r.Path)

	_ = RecordKnown(r.ID, id, dev, r.Path)
	markDevice(r, dev)

	// Opened, by whichever way it was accepted (the ask window at start,
	// the drive back while running): what was told about holding it back
	// is told again another time (review 7.2).
	_ = finder.UpdateIndex(func(ix *finder.Index) { ix.Untell("ask\x00" + r.Path + "\x00") })
}

// NoteWritten notes a generation confirmed on the brain's drive while it
// runs (the brain's Settle).
func NoteWritten(brain string, id store.Identity, path string) {
	_ = RecordKnown(brain, id, deviceOf(path), path)
}

// CheckAt is the check while running, before a brain whose drive came
// back is opened again: its numbers read in place.
func CheckAt(brain, path string) Verdict {
	id, err := store.IdentityOf(filepath.Join(path, "brain.sqlite"))
	if err != nil {
		return Verdict{OK: true}
	}

	marked := ""
	if r, err := read(path); err == nil {
		marked = r.Device
	}

	return checkKnown(brain, id, deviceOf(path), marked)
}

/*
 * markDevice writes into the brain's own marker the storage it is open on
 * (Root.Device), when that is strongly known and another than the marker
 * says: whole and atomically, every other field as it was, and only when
 * the marker still names this brain.
 */
func markDevice(r Root, dev deviceid.ID) {
	if !dev.Strong() {
		return
	}

	place := filepath.Join(r.Path, Marker)

	raw, err := os.ReadFile(place)
	if err != nil {
		return
	}

	// Numbers kept as they were written (review 8.6), not made floats.
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return
	}

	if id, _ := m["id"].(string); id != r.ID {
		return
	}

	if was, _ := m["device"].(string); was == dev.String() {
		return
	}

	m["device"] = dev.String()

	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return
	}

	_ = finder.WriteFileAtomic(place, out, 0o644)
}

/*
 * sameStorageAsKnown reports whether the brain at r is, by the storage's
 * own numbers, on the storage this computer last opened that copy on (or,
 * with no record, the one its marker names): strongly the same, and
 * written at least as far as was seen. Weak or unknown numbers are not.
 */
func sameStorageAsKnown(r Root) bool {
	id, err := store.IdentityOf(r.DatabasePath())
	if err != nil || id.Copy == "" || r.ID == "" {
		return false
	}

	dev := deviceOf(r.Path)

	knownMu.Lock()
	k, ok := readKnown()[r.ID+"/"+id.Copy]
	knownMu.Unlock()

	marked := r.Device
	if ok {
		if id.Generation < k.Generation {
			return false
		}

		marked = k.Device
	}

	same, known := deviceid.Same(deviceid.Parse(marked), dev)

	return same && known
}
