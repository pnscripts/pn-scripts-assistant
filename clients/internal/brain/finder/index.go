package finder

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"pn-scripts-assistant/internal/account"
)

// IndexName is the file in the program's settings folder that holds what
// was found, so a start reads one small file and looks at nothing else.
const IndexName = "found.json"

// Name is the program's folder under the account's settings folder.
const Name = "pn-scripts-assistant"

/*
 * Index is what the finder knows about this computer, kept between runs:
 * every brain, copy and skills folder it has seen (where, what, when last
 * there), every brain this computer has opened, and where the daily look
 * got to.
 *
 * The machine's own record, beside the note of where the brain is: never
 * inside a brain, which goes away with its drive.
 */
type Index struct {
	Version int `json:"version"`

	Brains []Brain   `json:"brains,omitempty"`
	Skills []Skills  `json:"skills,omitempty"`
	Opened []Opened  `json:"opened,omitempty"`
	Sweep  Sweep     `json:"sweep"`
	Told   []Told    `json:"told,omitempty"`
	Events []Event   `json:"events,omitempty"`
	Seen   time.Time `json:"seen,omitzero"`
}

// Skills is a folder of skills, and a fingerprint of which skills are in
// it, so the same folder moved elsewhere is known for what it is.
type Skills struct {
	Path      string    `json:"path"`
	Print     string    `json:"print"`
	Names     []string  `json:"names,omitempty"`
	LastThere time.Time `json:"last_there,omitzero"`
	Gone      bool      `json:"gone,omitempty"`
}

// Opened is one brain this computer opened: which, where, when.
type Opened struct {
	ID   string    `json:"id"`
	Path string    `json:"path"`
	At   time.Time `json:"at"`
	// Facts is how much it held then, so "the brain with your 1,000
	// memories" can be told from an empty one of the same id.
	Facts int `json:"facts"`
}

// Sweep is where the daily look got to.
type Sweep struct {
	Last    time.Time `json:"last,omitzero"`
	Started time.Time `json:"started,omitzero"`
	Left    []Pending `json:"left,omitempty"`
	Looked  int       `json:"looked,omitempty"`
}

// Told is something the person was told once and is not told again.
type Told struct {
	What string    `json:"what"`
	At   time.Time `json:"at"`
}

// Event is one thing the finder did or saw, for the record and the soak.
type Event struct {
	At   time.Time `json:"at"`
	What string    `json:"what"`
	Path string    `json:"path,omitempty"`
	To   string    `json:"to,omitempty"`
}

// MostEvents is how many events the index keeps.
const MostEvents = 200

// IndexPath is where the index is kept.
func IndexPath() (string, error) {
	dir, err := account.ConfigDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, Name, IndexName), nil
}

/*
 * LoadIndex reads the index. A missing one is an empty index; a damaged
 * one is moved aside (kept, named with when) and read as empty, because a
 * start must never stop over a file the program can make again.
 */
func LoadIndex() Index {
	path, err := IndexPath()
	if err != nil {
		return Index{}
	}

	return loadIndexAt(path)
}

func loadIndexAt(path string) Index {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Index{}
	}

	ix, err := ParseIndex(raw)
	if err != nil {
		_ = os.Rename(path, path+".damaged-"+time.Now().UTC().Format("20060102T150405"))

		return Index{}
	}

	return ix
}

// MostIndexBytes is as large as an index may be read.
const MostIndexBytes = 8 << 20

// ParseIndex reads an index, refusing what is not one.
func ParseIndex(raw []byte) (Index, error) {
	if len(raw) > MostIndexBytes {
		return Index{}, errTooLarge
	}

	var ix Index
	if err := json.Unmarshal(raw, &ix); err != nil {
		return Index{}, err
	}

	if ix.Version > IndexVersion {
		return Index{}, fmt.Errorf("the index was written by a newer release (%d)", ix.Version)
	}

	for _, b := range ix.Brains {
		if !filepath.IsAbs(b.Path) {
			return Index{}, errors.New("the index names a brain by a path that is not whole")
		}
	}

	return ix, nil
}

// IndexVersion is the shape of the index this release writes.
const IndexVersion = 1

/*
 * UpdateIndex changes the index under a lock, so the program and its own
 * daily look never write over each other: read, change, write whole.
 */
func UpdateIndex(change func(*Index)) error {
	path, err := IndexPath()
	if err != nil {
		return err
	}

	return updateIndexAt(path, change)
}

func updateIndexAt(path string, change func(*Index)) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()

	if err := lockFile(lock); err != nil {
		return err
	}
	defer unlockFile(lock)

	ix := loadIndexAt(path)
	change(&ix)
	ix.Version = IndexVersion

	if len(ix.Events) > MostEvents {
		ix.Events = ix.Events[len(ix.Events)-MostEvents:]
	}

	raw, err := json.MarshalIndent(ix, "", " ")
	if err != nil {
		return err
	}

	return WriteFileAtomic(path, raw, 0o600)
}

// Note puts a brain as found now in the index, replacing what was known
// of that path.
func (ix *Index) Note(b Brain) {
	for i := range ix.Brains {
		if ix.Brains[i].Path == b.Path {
			ix.Brains[i] = b

			return
		}
	}

	ix.Brains = append(ix.Brains, b)

	sort.Slice(ix.Brains, func(i, j int) bool { return ix.Brains[i].Path < ix.Brains[j].Path })
}

// Forget takes a path out of the index's brains.
func (ix *Index) Forget(path string) {
	out := ix.Brains[:0]

	for _, b := range ix.Brains {
		if b.Path != path {
			out = append(out, b)
		}
	}

	ix.Brains = out
}

// NoteOpened writes down that a brain was opened, newest first, one line
// per id and path.
func (ix *Index) NoteOpened(o Opened) {
	out := []Opened{o}

	for _, old := range ix.Opened {
		if old.ID != o.ID || old.Path != o.Path {
			out = append(out, old)
		}
	}

	if len(out) > 50 {
		out = out[:50]
	}

	ix.Opened = out
}

// Add records an event.
func (ix *Index) Add(e Event) {
	if e.At.IsZero() {
		e.At = time.Now()
	}

	ix.Events = append(ix.Events, e)
}

// WasTold reports whether the person was told this already, and notes
// that they are being told now when they were not.
func (ix *Index) WasTold(what string) bool {
	for _, t := range ix.Told {
		if t.What == what {
			return true
		}
	}

	ix.Told = append(ix.Told, Told{What: what, At: time.Now()})

	return false
}

// WithFileLock runs fn holding the exclusive lock of path's ".lock" file,
// across processes as well as within this one (the same lock the index
// is written under).
func WithFileLock(path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()

	if err := lockFile(lock); err != nil {
		return err
	}
	defer unlockFile(lock)

	return fn()
}

// Untell forgets every line told whose key starts with prefix, so it is
// told again the next time (a drive held back, accepted, held back again).
func (ix *Index) Untell(prefix string) {
	kept := ix.Told[:0]

	for _, t := range ix.Told {
		if !strings.HasPrefix(t.What, prefix) {
			kept = append(kept, t)
		}
	}

	ix.Told = kept
}
