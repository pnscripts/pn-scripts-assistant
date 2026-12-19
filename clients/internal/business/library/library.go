/*
 * Package library is the shared library of an office: documents and skills
 * that one seat publishes and every seat's assistant then has, as if they
 * were the person's own.
 *
 * In the office folder an item is two things. The file itself, kept under
 * the SHA-256 of what is in it (library/files/<sha256>/<name>), and an
 * entry (library/entries/<id>.json) that says what it is, who published it
 * and when, signed by that seat's key. Taking something out of the library
 * is an entry too, one that says "removed".
 *
 * The folder can be written by anybody who reaches it, so a seat believes
 * an entry only when all of this holds:
 *
 *   - it is signed by the key the believed manifest gives the seat it
 *     names, and that seat publishes (an admin always does);
 *   - the file in the folder has exactly the hash and size the entry says;
 *   - a removal is signed by the seat that published the thing, or by an
 *     admin. Nobody else takes a colleague's document away.
 *
 * A seat that was removed from the office is in no roster, so everything it
 * published stops being believed and leaves every mirror by itself.
 *
 * Each seat keeps a mirror of what it believes, inside its own brain.
 * Mirror works out what to copy and what to take away and writes nothing;
 * Plan.Apply does it, and never writes outside the folder it was given. A
 * skill whose signature or hash fails is therefore never on the disk for
 * the assistant to load.
 */
package library

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/business/office"
)

// Kind is what an item is.
type Kind string

const (
	// Document is one file the assistant reads and cites.
	Document Kind = "document"

	// Skill is the text of one SKILL.md.
	Skill Kind = "skill"
)

// Kinds are every kind, in the order a page lists them.
func Kinds() []Kind { return []Kind{Document, Skill} }

// The most a file may be.
const (
	MaxDocument = 50 << 20
	MaxSkill    = 1 << 20 // a skill is text somebody wrote
	MaxEntry    = 16 << 10
)

// MaxFor is the most a file of that kind may be.
func MaxFor(k Kind) int64 {
	if k == Skill {
		return MaxSkill
	}

	return MaxDocument
}

// Entry is one line of the library's history: something published, or
// something removed. The order of the fields is the order they are signed
// in.
type Entry struct {
	ID      string    `json:"id"`
	Kind    Kind      `json:"kind"`
	Name    string    `json:"name"`   // the file's name, a plain one
	SHA256  string    `json:"sha256"` // of the file, in hex
	Size    int64     `json:"size"`
	By      string    `json:"by"` // the seat that signed this
	At      time.Time `json:"at"`
	Removed bool      `json:"removed"`
	Sig     string    `json:"sig"`
}

// The fixed reasons an entry is not believed, or a publication refused.
const (
	BadEntry     = "entry.bad"           // not an entry, or named for another id
	BadSignature = "entry.signature"     // not signed by the seat it names
	SeatUnknown  = "entry.seat_unknown"  // by a seat the office does not have (any more)
	NotPublisher = "entry.not_publisher" // by a seat that may not publish
	NotYours     = "entry.not_yours"     // a removal by somebody who is neither the publisher nor an admin
	BadFile      = "entry.file"          // the file is missing or is not what the entry says
	TooBig       = "entry.too_big"
	BadName      = "entry.name"
	BadKind      = "entry.kind"
	NotThere     = "entry.not_there" // a removal of something that is not in the library
	NotText      = "entry.not_text"  // a skill that is not text
)

// ReasonKeys are every reason this package gives, in a fixed order.
func ReasonKeys() []string {
	return []string{BadEntry, BadSignature, SeatUnknown, NotPublisher, NotYours, BadFile, TooBig, BadName, BadKind, NotThere, NotText}
}

// Refusal is why something was not done or not believed.
type Refusal struct {
	Key  string
	What string
}

func (r *Refusal) Error() string { return "library: " + r.What }

// Why is the fixed reason in an error: this package's, or the office
// folder's (a link, a file too large); empty for anything else.
func Why(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Key
	}

	return office.Why(err)
}

func refuse(key, format string, args ...any) error {
	return &Refusal{Key: key, What: fmt.Sprintf(format, args...)}
}

/*
 * CleanName is the name a file is shared under: the last part of what was
 * given, whichever way its slashes lean, with everything a file system
 * could read as more than a name replaced or taken off. "../../x" is "x".
 * A name that cleans to nothing is refused.
 *
 * It is for a file somebody at this computer chose to publish. A name READ
 * from the office folder is never cleaned: it is plain already or the
 * entry is refused.
 */
func CleanName(given string) (string, error) {
	name := strings.ToValidUTF8(given, "_")

	if cut := strings.LastIndexAny(name, `/\`); cut >= 0 {
		name = name[cut+1:]
	}

	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r) || r == 0x2028 || r == 0x2029:
			return -1
		case strings.ContainsRune(`<>:"|?*`, r):
			return '_'
		}

		return r
	}, name)

	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	name = strings.TrimRight(strings.TrimSpace(name), ". ")

	// Kept to 120 bytes with its ending, cut between characters.
	if len(name) > 120 {
		ext := filepath.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}

		stem := name[:len(name)-len(ext)]
		for len(stem)+len(ext) > 120 {
			_, size := utf8.DecodeLastRuneInString(stem)
			stem = stem[:len(stem)-size]
		}

		name = strings.TrimRight(stem, ". ") + ext
	}

	if !office.ValidFileName(name) {
		// A name Windows keeps for a device is still somebody's file.
		if name != "" && office.ValidFileName("_"+name) {
			return "_" + name, nil
		}

		return "", refuse(BadName, "%q is not a name a file can be shared under", given)
	}

	return name, nil
}

func (e Entry) signedBytes() ([]byte, error) {
	e.Sig = ""

	return json.Marshal(e)
}

func sign(e Entry, key ed25519.PrivateKey) (Entry, error) {
	raw, err := e.signedBytes()
	if err != nil {
		return e, err
	}

	e.Sig, err = office.Sign(key, office.PurposeEntry, raw)

	return e, err
}

var shaOf = func(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// shaped is whether e has the form of an entry.
func shaped(e Entry) error {
	if !office.ValidID(e.ID) || !office.ValidID(e.By) || e.At.IsZero() {
		return refuse(BadEntry, "not an entry")
	}

	if e.Kind != Document && e.Kind != Skill {
		return refuse(BadKind, "%q is not a kind of thing in the library", e.Kind)
	}

	if !office.ValidFileName(e.Name) || e.Kind == Skill && !strings.HasSuffix(strings.ToLower(e.Name), ".md") {
		return refuse(BadName, "the name is not a plain file name")
	}

	if _, err := office.LibraryFile(e.SHA256, e.Name); err != nil {
		return refuse(BadEntry, "the hash is not one")
	}

	if e.Size < 0 || e.Size > MaxFor(e.Kind) {
		return refuse(TooBig, "larger than a %s may be", e.Kind)
	}

	return nil
}

/*
 * Verify is whether e is believed under roster: its form, the seat it
 * names, that seat's right to publish and its signature. The file is not
 * looked at here, and neither is a removal's right to remove, which
 * depends on what it removes (Shelf).
 */
func Verify(e Entry, roster []office.Seat) error {
	if err := shaped(e); err != nil {
		return err
	}

	seat, ok := office.SeatIn(roster, e.By)
	if !ok {
		return refuse(SeatUnknown, "seat %s is not in the office", e.By)
	}

	raw, err := e.signedBytes()
	if err != nil || !office.Fits(seat.Key, office.PurposeEntry, raw, e.Sig) {
		return refuse(BadSignature, "not signed by seat %s", e.By)
	}

	if !e.Removed && !seat.Publishes && seat.Role != office.Admin {
		return refuse(NotPublisher, "seat %s may not publish", e.By)
	}

	return nil
}

/*
 * Publish puts a file into the shared library under name: the file first,
 * by its hash, then the signed entry. In that order, so an entry never
 * names a file that is not there yet. The same name published again
 * replaces what was there for every seat (the newest believed entry wins).
 *
 * The publishing seat's right to publish is not checked here: this
 * function has no manifest. The caller asks the believed manifest first,
 * and every seat checks again by itself when it reads the entry.
 */
func Publish(folder string, kind Kind, name string, data []byte, seat string, key ed25519.PrivateKey, now time.Time) (Entry, error) {
	var none Entry

	if kind != Document && kind != Skill {
		return none, refuse(BadKind, "%q is not a kind of thing in the library", kind)
	}

	clean, err := CleanName(name)
	if err != nil {
		return none, err
	}

	if int64(len(data)) > MaxFor(kind) {
		return none, refuse(TooBig, "%d bytes, and a %s may be %d", len(data), kind, MaxFor(kind))
	}

	if kind == Skill {
		if !strings.HasSuffix(strings.ToLower(clean), ".md") {
			return none, refuse(BadName, "a skill is a .md file")
		}

		if !utf8.Valid(data) || strings.ContainsRune(string(data), 0) || len(strings.TrimSpace(string(data))) == 0 {
			return none, refuse(NotText, "a skill is text")
		}
	}

	id, err := office.NewID("e")
	if err != nil {
		return none, err
	}

	e, err := sign(Entry{
		ID: id, Kind: kind, Name: clean, SHA256: shaOf(data), Size: int64(len(data)), By: seat, At: office.Stamp(now),
	}, key)
	if err != nil {
		return none, err
	}

	if err := shaped(e); err != nil {
		return none, err
	}

	fileRel, err := office.LibraryFile(e.SHA256, e.Name)
	if err != nil {
		return none, err
	}

	if err := office.WriteFile(folder, fileRel, data); err != nil {
		return none, err
	}

	return e, writeEntry(folder, e)
}

/*
 * Remove takes what e published out of the library by writing a removal,
 * signed by seat. Believed by the others only when seat published e or is
 * an admin; the file itself stays in the folder (another entry may share
 * it) and simply is not mirrored any more.
 */
func Remove(folder string, e Entry, seat string, key ed25519.PrivateKey, now time.Time) (Entry, error) {
	if err := shaped(e); err != nil {
		return Entry{}, err
	}

	id, err := office.NewID("e")
	if err != nil {
		return Entry{}, err
	}

	// Never dated before what it removes, whatever this computer's clock
	// says: a removal that sorts first removes nothing.
	at := office.Stamp(now)
	if !at.After(e.At) {
		at = e.At.Add(time.Second)
	}

	r, err := sign(Entry{
		ID: id, Kind: e.Kind, Name: e.Name, SHA256: e.SHA256, Size: e.Size, By: seat, At: at, Removed: true,
	}, key)
	if err != nil {
		return Entry{}, err
	}

	return r, writeEntry(folder, r)
}

func writeEntry(folder string, e Entry) error {
	rel, err := office.EntryFile(e.ID)
	if err != nil {
		return err
	}

	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}

	return office.WriteFile(folder, rel, append(raw, '\n'))
}

// Refused is an entry file that was not believed.
type Refused struct {
	File string `json:"file"` // the entry's file name
	Name string `json:"name,omitempty"`
	By   string `json:"by,omitempty"`
	Why  string `json:"why"`
}

// Shelf is what the library holds now, as one seat believes it.
type Shelf struct {
	// Items are the believed, current items: one for each kind and name,
	// sorted by kind, then name.
	Items []Entry `json:"items"`

	// Refused are the entry files that were not believed, sorted by file.
	Refused []Refused `json:"refused"`
}

/*
 * Read is the library in the folder as a seat with this roster believes
 * it.
 *
 * For each kind and name the believed entries are gone through from the
 * oldest to the newest (by time, then by id, so every seat reads the same
 * history in the same order): a publication replaces what was there, a
 * removal by the publisher of what is there or by an admin empties the
 * place, and a removal by anybody else is refused and changes nothing.
 *
 * The file of the entry that wins is then checked against its hash. If it
 * fails the entry is refused and the history is gone through again without
 * it: the newest entry that can be believed wins, never a tampered file
 * and never nothing because of one.
 *
 * have, when not nil, says a file is already known to be right (the mirror
 * has it), so a 50 MB document is not hashed again on every look.
 */
func Read(folder string, roster []office.Seat, have func(Entry) bool) (Shelf, error) {
	var shelf Shelf

	names, err := office.List(folder, office.EntriesDir)
	if err != nil {
		return shelf, err
	}

	var believed []Entry

	fileOf := map[string]string{}

	for _, name := range names {
		id, ok := office.IDOfFile(name, ".json")
		if !ok {
			shelf.Refused = append(shelf.Refused, Refused{File: name, Why: BadEntry})

			continue
		}

		raw, err := office.ReadFile(folder, office.EntriesDir+"/"+name, MaxEntry)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue // removed while this was looking
			}

			shelf.Refused = append(shelf.Refused, Refused{File: name, Why: orBad(err)})

			continue
		}

		var e Entry
		if err := office.Strict(raw, &e); err != nil || e.ID != id {
			shelf.Refused = append(shelf.Refused, Refused{File: name, Why: BadEntry})

			continue
		}

		if err := Verify(e, roster); err != nil {
			shelf.Refused = append(shelf.Refused, Refused{File: name, Name: e.Name, By: e.By, Why: Why(err)})

			continue
		}

		believed = append(believed, e)
		fileOf[e.ID] = name
	}

	sort.SliceStable(believed, func(a, b int) bool {
		if !believed[a].At.Equal(believed[b].At) {
			return believed[a].At.Before(believed[b].At)
		}

		return believed[a].ID < believed[b].ID
	})

	type place struct {
		kind Kind
		name string
	}

	history := map[place][]Entry{}

	var places []place

	for _, e := range believed {
		p := place{e.Kind, e.Name}
		if _, seen := history[p]; !seen {
			places = append(places, p)
		}

		history[p] = append(history[p], e)
	}

	sort.Slice(places, func(a, b int) bool {
		if places[a].kind != places[b].kind {
			return places[a].kind < places[b].kind
		}

		return places[a].name < places[b].name
	})

	badFile := map[string]bool{}

	for _, p := range places {
		for {
			var (
				current  *Entry
				notYours []Refused
			)

			for i := range history[p] {
				e := history[p][i]

				if badFile[e.ID] {
					continue
				}

				if !e.Removed {
					current = &history[p][i]

					continue
				}

				// A removal of nothing removes nothing.
				if current == nil {
					continue
				}

				if remover, _ := office.SeatIn(roster, e.By); remover.Role == office.Admin || e.By == current.By {
					current = nil
				} else {
					notYours = append(notYours, Refused{File: fileOf[e.ID], Name: e.Name, By: e.By, Why: NotYours})
				}
			}

			if current != nil && !(have != nil && have(*current)) {
				if _, err := Fetch(folder, *current); err != nil {
					if Why(err) == "" {
						return shelf, err // the folder went away: not the entry's fault
					}

					// Gone through again without it.
					badFile[current.ID] = true
					shelf.Refused = append(shelf.Refused, Refused{File: fileOf[current.ID], Name: current.Name, By: current.By, Why: Why(err)})

					continue
				}
			}

			if current != nil {
				shelf.Items = append(shelf.Items, *current)
			}

			shelf.Refused = append(shelf.Refused, notYours...)

			break
		}
	}

	sort.Slice(shelf.Refused, func(a, b int) bool { return shelf.Refused[a].File < shelf.Refused[b].File })

	return shelf, nil
}

func orBad(err error) string {
	if why := Why(err); why != "" {
		return why
	}

	return BadEntry
}

/*
 * Fetch reads the file of an entry from the office folder and gives it
 * back only when it is exactly what the entry says: the size, then the
 * hash. A file somebody changed in the folder is BadFile.
 */
func Fetch(folder string, e Entry) ([]byte, error) {
	rel, err := office.LibraryFile(e.SHA256, e.Name)
	if err != nil {
		return nil, refuse(BadEntry, "not an entry")
	}

	// The limit is the entry's own size: a file swapped for a larger one
	// is refused before it is read.
	data, err := office.ReadFile(folder, rel, e.Size)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if _, gone := os.Stat(folder); gone != nil {
				return nil, gone
			}

			return nil, refuse(BadFile, "the file of %s is not in the folder", e.Name)
		}

		if office.Why(err) != "" {
			return nil, refuse(BadFile, "the file of %s is not what was published: %v", e.Name, err)
		}

		return nil, err
	}

	if int64(len(data)) != e.Size || shaOf(data) != e.SHA256 {
		return nil, refuse(BadFile, "the file of %s is not what was published", e.Name)
	}

	return data, nil
}

/*
 * The mirror: the copy of the library a seat keeps inside its own brain.
 *
 *	<into>/documents/<name>   handed to the learning of documents
 *	<into>/skills/<name>      the skills source "office"
 *	<into>/mirror.json        what is there, by hash
 */
const (
	DocumentsDir = "documents"
	SkillsDir    = "skills"
	indexFile    = "mirror.json"
)

// DirOf is the folder of the mirror a kind is kept in.
func DirOf(k Kind) string {
	if k == Skill {
		return SkillsDir
	}

	return DocumentsDir
}

// Copy is one file to bring into the mirror.
type Copy struct {
	Entry Entry  `json:"entry"`
	To    string `json:"to"` // inside the mirror, with forward slashes
}

// Plan is what to do to a mirror so it holds exactly what the seat
// believes is in the library.
type Plan struct {
	Add     []Copy    `json:"add"`
	Remove  []string  `json:"remove"` // inside the mirror, with forward slashes
	Keep    []Entry   `json:"keep"`   // there already, and right
	Refused []Refused `json:"refused"`

	folder, into string
}

// Empty reports whether there is nothing to do.
func (p Plan) Empty() bool { return len(p.Add) == 0 && len(p.Remove) == 0 }

type index struct {
	Files map[string]indexed `json:"files"` // by the path inside the mirror
}

type indexed struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func readIndex(into string) index {
	idx := index{Files: map[string]indexed{}}

	raw, err := office.ReadFile(into, indexFile, office.MaxManifest)
	if err != nil {
		return idx
	}

	var read index
	if json.Unmarshal(raw, &read) == nil && read.Files != nil {
		return read
	}

	return idx
}

// fresh reports whether the mirror already holds e: the index says so and
// a plain file of that size is there.
func fresh(into string, idx index, e Entry) bool {
	rel := DirOf(e.Kind) + "/" + e.Name

	if got, ok := idx.Files[rel]; !ok || got.SHA256 != e.SHA256 || got.Size != e.Size {
		return false
	}

	info, err := os.Lstat(filepath.Join(into, DirOf(e.Kind), e.Name))

	return err == nil && info.Mode().IsRegular() && info.Size() == e.Size
}

/*
 * Mirror works out what to add to and remove from the mirror in into so it
 * holds exactly the believed library of folder under roster. It writes
 * nothing; Apply does.
 *
 * With an empty roster nothing is believed, and the plan is to remove
 * everything. So when the office is held, or its licence has ended, the
 * caller does not call Mirror at all: what is already on the computer
 * stays the person's.
 */
func Mirror(folder string, roster []office.Seat, into string) (Plan, error) {
	plan := Plan{folder: folder, into: into}

	if into == "" {
		return plan, errors.New("library: no folder to mirror into")
	}

	idx := readIndex(into)

	shelf, err := Read(folder, roster, func(e Entry) bool { return fresh(into, idx, e) })
	if err != nil {
		return plan, err
	}

	plan.Refused = shelf.Refused
	wanted := map[string]bool{}

	for _, e := range shelf.Items {
		rel := DirOf(e.Kind) + "/" + e.Name
		wanted[rel] = true

		if fresh(into, idx, e) {
			plan.Keep = append(plan.Keep, e)
		} else {
			plan.Add = append(plan.Add, Copy{Entry: e, To: rel})
		}
	}

	for _, dir := range []string{DocumentsDir, SkillsDir} {
		entries, err := os.ReadDir(filepath.Join(into, dir))
		if err != nil {
			continue // not there yet, or not a folder: nothing of ours to remove
		}

		for _, d := range entries {
			rel := dir + "/" + d.Name()

			// Whatever is there that is not wanted goes, a link as the
			// link it is. A folder is not ours and is left.
			if !wanted[rel] && !d.IsDir() && office.ValidFileName(d.Name()) {
				plan.Remove = append(plan.Remove, rel)
			}
		}
	}

	sort.Strings(plan.Remove)

	return plan, nil
}

/*
 * Apply carries a plan out: removes what left the library, then copies
 * what joined it, each file read again from the office folder and checked
 * against its entry on the way, written whole or not at all.
 *
 * Every path it touches is a fixed folder of the mirror and a plain file
 * name, looked at part by part: a link planted in the mirror is refused,
 * not followed. Nothing is ever written outside into.
 *
 * A file that fails now (changed in the folder since the plan was made) is
 * skipped and named in the error; the rest is still done, and the next
 * look plans again.
 */
func (p Plan) Apply() error {
	return p.ApplyWith(func(dir string) error { return os.MkdirAll(dir, 0o700) })
}

/*
 * ApplyWith is Apply with the mirror's own folder made by mkdir. The
 * mirror lies inside a brain, and a brain that was carried away must not
 * be made anew where it was: the caller's mkdir refuses then, and nothing
 * is written.
 */
func (p Plan) ApplyWith(mkdir func(dir string) error) error {
	if p.into == "" || mkdir == nil {
		return errors.New("library: not a plan made by Mirror")
	}

	account.Guard(p.into)

	if err := mkdir(p.into); err != nil {
		return err
	}

	idx := readIndex(p.into)

	var failed []string

	for _, rel := range p.Remove {
		if !inMirror(rel) {
			return fmt.Errorf("library: %q is not a file of the mirror", rel)
		}

		if err := office.RemoveFile(p.into, rel); err != nil {
			failed = append(failed, rel)

			continue
		}

		delete(idx.Files, rel)
	}

	for _, c := range p.Add {
		rel := DirOf(c.Entry.Kind) + "/" + c.Entry.Name

		if c.To != rel || !inMirror(rel) {
			return fmt.Errorf("library: %q is not where %s belongs in the mirror", c.To, c.Entry.Name)
		}

		data, err := Fetch(p.folder, c.Entry)
		if err != nil {
			failed = append(failed, rel)

			continue
		}

		if err := office.WriteFile(p.into, rel, data); err != nil {
			failed = append(failed, rel)

			continue
		}

		idx.Files[rel] = indexed{SHA256: c.Entry.SHA256, Size: c.Entry.Size}
	}

	raw, err := json.Marshal(idx)
	if err != nil {
		return err
	}

	if err := office.WriteFile(p.into, indexFile, raw); err != nil {
		return err
	}

	if len(failed) > 0 {
		return fmt.Errorf("library: %d of the mirror's files could not be brought up to date: %s", len(failed), strings.Join(failed, ", "))
	}

	return nil
}

// inMirror reports whether rel is a plain file name in one of the two
// folders of a mirror.
func inMirror(rel string) bool {
	dir, name, ok := strings.Cut(rel, "/")

	return ok && (dir == DocumentsDir || dir == SkillsDir) && office.ValidFileName(name)
}
