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
 * One place, one name. Two names that a disk may keep as one file are one
 * place in the library (Fold): names that are equal once every letter is
 * made lower case and every combining diacritical mark (an accent of
 * Latin, Greek or Cyrillic written as a mark of its own after its letter,
 * U+0300 to U+036F) is dropped. The marks of other scripts are letters
 * there (vowel signs) and stay. "Rules.md", "rules.md" and
 * "Ru\u0301les.md" are one place. The first of them to be published
 * holds the place under its own spelling; a later one under another
 * spelling is refused (NameClash), when it is published and by every seat
 * that reads it. The standard library has no table to tell that an
 * accented letter written as ONE character and the same letter written
 * with a combining mark are the same letter, so those two are still two
 * places: a known limit, on the disks that keep them as one file (macOS).
 *
 * Nothing comes back by deleting a file. An entry is a file anybody who
 * reaches the folder can delete, and the history is read from the files
 * that are there. So each seat remembers, with its own sealed state, the
 * newest entry it believed for every place (Memory), a removal among
 * them, and takes nothing older for that place: an older publication the
 * folder offers after the newer entry was deleted is refused (Older), and
 * what the seat had stays. A newer entry, a removal by an admin among
 * them, wins as before.
 *
 * Each seat keeps a mirror of what it believes, inside its own brain.
 * Mirror works out what to copy and what to take away and writes nothing;
 * Plan.Apply does it, and never writes outside the folder it was given. A
 * skill whose signature or hash fails is therefore never on the disk for
 * the assistant to load.
 */
package library

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	NotThere     = "entry.not_there"  // a removal of something that is not in the library
	NotText      = "entry.not_text"   // a skill that is not text
	Older        = "entry.older"      // older than what this computer already had in that place: not taken
	NameClash    = "entry.name_clash" // a name that differs from one in the library only by case or by accents
)

// ReasonKeys are every reason this package gives, in a fixed order.
func ReasonKeys() []string {
	return []string{BadEntry, BadSignature, SeatUnknown, NotPublisher, NotYours, BadFile, TooBig, BadName, BadKind, NotThere, NotText, Older, NameClash}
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

/*
 * Fold is a name as the library keeps places by: every letter lower case,
 * and the combining diacritical marks (U+0300 to U+036F: the accents of
 * Latin, Greek and Cyrillic written as marks of their own) dropped. Two
 * names with one fold are one place.
 *
 * Only that block. In Devanagari, Thai, Arabic, Hebrew and many other
 * scripts a combining mark is a letter (a vowel sign), and dropping it
 * would make two different words one place.
 */
func Fold(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 0x0300 && r <= 0x036F {
			return -1
		}

		return unicode.ToLower(r)
	}, strings.ToLower(name))
}

// Place is the place in the library a kind and a name are: one item at
// most is there at a time.
func Place(kind Kind, name string) string { return string(kind) + "/" + Fold(name) }

/*
 * Memory is what a seat remembers of the library: for each place, the
 * newest entry it believed there, a removal or a publication whose file it
 * had checked. Kept by the seat with its sealed state.
 */
type Memory map[string]Entry

// newer is whether a comes after b in the one order every seat reads the
// library's history in: by time, then by id.
func newer(a, b Entry) bool {
	if !a.At.Equal(b.At) {
		return a.At.After(b.At)
	}

	return a.ID > b.ID
}

// Take remembers e for its place when it is newer than what is there.
// It reports whether anything changed.
func (m Memory) Take(e Entry) bool {
	p := Place(e.Kind, e.Name)

	if had, ok := m[p]; ok && !newer(e, had) {
		return false
	}

	m[p] = e

	return true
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
	return PublishIn(folder, kind, name, data, seat, key, now, nil)
}

/*
 * PublishIn is Publish with the file written a piece at a time: tick, when
 * not nil, is told after every piece how many bytes it was, so a large
 * document over a slow share is known to be still on its way.
 */
func PublishIn(folder string, kind Kind, name string, data []byte, seat string, key ed25519.PrivateKey, now time.Time, tick func(n int64)) (Entry, error) {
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

	if err := office.WriteStream(folder, fileRel, bytes.NewReader(data), tick, nil); err != nil {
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

	// Newest is what to remember of this reading: for each place, the
	// entry that decided it, when that is a removal or a publication whose
	// file is known to be right (Memory).
	Newest Memory `json:"-"`
}

// Reading is how a seat reads the library.
type Reading struct {
	// Have, when not nil, says a file is already known to be right (the
	// mirror has it), so a 50 MB document is not hashed again on every
	// look.
	Have func(Entry) bool

	// Unchecked reads the entries only: no file is opened. For a list,
	// and for a mirror that checks each file while it brings it over.
	Unchecked bool

	// Bad, when not nil, says the file of an entry is known NOT to be
	// what the entry says (it failed while being brought over): the entry
	// is refused as if it had been checked here.
	Bad func(Entry) bool

	// Known is what the seat remembers (Memory). Nothing older than it is
	// taken for a place.
	Known Memory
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
	return ReadWith(folder, roster, Reading{Have: have})
}

/*
 * ReadWith is Read as a seat does it that remembers what it believed
 * before (r.Known) and may leave the checking of files to the bringing
 * over (r.Unchecked, r.Bad).
 *
 * A place is a kind and a folded name (Place). In it, the first
 * publication holds the place under its own spelling for as long as it is
 * there: a publication under another spelling of the same place is
 * refused (NameClash).
 *
 * Then the memory. When what the folder gives for a place is older than
 * the entry the seat remembers there, or the folder gives nothing for it,
 * the entry files that said otherwise are gone from the folder: the
 * remembered entry stands (its item stays, or its removal stays a
 * removal) and what the folder offers instead is refused (Older). A
 * remembered entry counts only while it is still believed under the
 * roster: what a seat that left published leaves with it, as before.
 */
func ReadWith(folder string, roster []office.Seat, r Reading) (Shelf, error) {
	shelf := Shelf{Newest: Memory{}}
	have := r.Have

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

	history := map[string][]Entry{}

	var places []string

	for _, e := range believed {
		p := Place(e.Kind, e.Name)
		if _, seen := history[p]; !seen {
			places = append(places, p)
		}

		history[p] = append(history[p], e)
	}

	// What the seat remembers and still believes, the places the folder
	// says nothing about any more among them.
	known := Memory{}

	for p, e := range r.Known {
		if p != Place(e.Kind, e.Name) || Verify(e, roster) != nil {
			continue
		}

		known[p] = e

		if _, seen := history[p]; !seen {
			places = append(places, p)
		}
	}

	sort.Strings(places)

	badFile := map[string]bool{}

	for _, p := range places {
		for {
			var (
				current, decider *Entry
				checked          bool
				aside            []Refused
			)

			for i := range history[p] {
				e := history[p][i]
				if badFile[e.ID] {
					continue
				}

				if !e.Removed {
					// The place is held under another spelling.
					if current != nil && current.Name != e.Name {
						aside = append(aside, Refused{File: fileOf[e.ID], Name: e.Name, By: e.By, Why: NameClash})

						continue
					}

					current, decider = &history[p][i], &history[p][i]

					continue
				}

				// A removal of nothing removes nothing.
				if current == nil || current.Name != e.Name {
					continue
				}

				if remover, _ := office.SeatIn(roster, e.By); remover.Role == office.Admin || e.By == current.By {
					current, decider = nil, &history[p][i]
				} else {
					aside = append(aside, Refused{File: fileOf[e.ID], Name: e.Name, By: e.By, Why: NotYours})
				}
			}

			had, remembered := known[p]

			// Older than what this seat had there, or nothing at all:
			// the remembered entry stands.
			if remembered && (decider == nil || newer(had, *decider)) {
				offered := Refused{Name: had.Name, By: had.By, Why: Older}
				if decider != nil {
					offered = Refused{File: fileOf[decider.ID], Name: decider.Name, By: decider.By, Why: Older}
				}

				shelf.Refused = append(append(shelf.Refused, offered), aside...)
				shelf.Newest[p] = had

				if !had.Removed {
					shelf.Items = append(shelf.Items, had)
				}

				break
			}

			if current != nil {
				switch {
				case r.Bad != nil && r.Bad(*current):
					badFile[current.ID] = true
					shelf.Refused = append(shelf.Refused, Refused{File: fileOf[current.ID], Name: current.Name, By: current.By, Why: BadFile})

					continue
				case have != nil && have(*current):
					checked = true
				case r.Unchecked:
				default:
					if _, err := Fetch(folder, *current); err != nil {
						if Why(err) == "" {
							return shelf, err // the folder went away: not the entry's fault
						}

						// Gone through again without it.
						badFile[current.ID] = true
						shelf.Refused = append(shelf.Refused, Refused{File: fileOf[current.ID], Name: current.Name, By: current.By, Why: Why(err)})

						continue
					}

					checked = true
				}

				shelf.Items = append(shelf.Items, *current)
			}

			// Remembered: a removal, or a publication whose file is right.
			if decider != nil && (decider.Removed || checked) {
				shelf.Newest[p] = *decider
			} else if remembered {
				shelf.Newest[p] = had
			}

			shelf.Refused = append(shelf.Refused, aside...)

			break
		}
	}

	sort.SliceStable(shelf.Items, func(a, b int) bool {
		if shelf.Items[a].Kind != shelf.Items[b].Kind {
			return shelf.Items[a].Kind < shelf.Items[b].Kind
		}

		return shelf.Items[a].Name < shelf.Items[b].Name
	})

	sort.SliceStable(shelf.Refused, func(a, b int) bool { return shelf.Refused[a].File < shelf.Refused[b].File })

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

	// Newest is what to remember of the reading this plan was made from
	// (Shelf.Newest); an entry of Add is remembered when it was brought.
	Newest Memory `json:"-"`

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
	return MirrorWith(folder, roster, into, Reading{})
}

/*
 * MirrorWith is Mirror by a seat that remembers (r.Known) and that may
 * leave the checking of a new file to the bringing over (r.Unchecked: the
 * file is then read once, by Bring, and not once to check and once to
 * copy). r.Have is the mirror's own and is not asked.
 */
func MirrorWith(folder string, roster []office.Seat, into string, r Reading) (Plan, error) {
	plan := Plan{folder: folder, into: into}

	if into == "" {
		return plan, errors.New("library: no folder to mirror into")
	}

	idx := readIndex(into)
	r.Have = func(e Entry) bool { return fresh(into, idx, e) }

	shelf, err := ReadWith(folder, roster, r)
	if err != nil {
		return plan, err
	}

	plan.Refused, plan.Newest = shelf.Refused, shelf.Newest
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
	var failed []string

	if err := p.Clear(mkdir); err != nil {
		var some *notAll
		if !errors.As(err, &some) {
			return err
		}

		failed = append(failed, some.files...)
	}

	for _, c := range p.Add {
		rel := DirOf(c.Entry.Kind) + "/" + c.Entry.Name
		if c.To != rel || !inMirror(rel) {
			return fmt.Errorf("library: %q is not where %s belongs in the mirror", c.To, c.Entry.Name)
		}

		if err := p.Bring(c, nil); err != nil {
			failed = append(failed, rel)
		}
	}

	if len(failed) > 0 {
		return &notAll{files: failed}
	}

	return nil
}

// notAll is a mirror that could not be brought up to date in every file.
type notAll struct{ files []string }

func (e *notAll) Error() string {
	return fmt.Sprintf("library: %d of the mirror's files could not be brought up to date: %s", len(e.files), strings.Join(e.files, ", "))
}

/*
 * Clear is the first half of carrying a plan out: the mirror's folder is
 * made, and what left the library is removed from it. Quick: nothing is
 * read from the office folder.
 */
func (p Plan) Clear(mkdir func(dir string) error) error {
	if p.into == "" || mkdir == nil {
		return errors.New("library: not a plan made by Mirror")
	}

	account.Guard(p.into)

	if err := mkdir(p.into); err != nil {
		return err
	}

	if len(p.Remove) == 0 {
		return nil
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

	if err := writeIndex(p.into, idx); err != nil {
		return err
	}

	if len(failed) > 0 {
		return &notAll{files: failed}
	}

	return nil
}

func writeIndex(into string, idx index) error {
	raw, err := json.Marshal(idx)
	if err != nil {
		return err
	}

	return office.WriteFile(into, indexFile, raw)
}

/*
 * Bring brings one file of a plan into the mirror: read from the office
 * folder a piece at a time and written beside its place, hashed on the
 * way, and put in its place only when it is exactly what its entry says.
 * The file is read ONCE. tick, when not nil, is told after every piece
 * how many bytes it was.
 *
 * A file that is not what was published (BadFile) leaves the mirror as it
 * was. Clear has made the mirror's folder.
 */
func (p Plan) Bring(c Copy, tick func(n int64)) error {
	if p.into == "" {
		return errors.New("library: not a plan made by Mirror")
	}

	rel := DirOf(c.Entry.Kind) + "/" + c.Entry.Name
	if c.To != rel || !inMirror(rel) {
		return fmt.Errorf("library: %q is not where %s belongs in the mirror", c.To, c.Entry.Name)
	}

	account.Guard(p.into)

	from, err := office.LibraryFile(c.Entry.SHA256, c.Entry.Name)
	if err != nil {
		return refuse(BadEntry, "not an entry")
	}

	src, _, err := office.OpenFile(p.folder, from, c.Entry.Size)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if _, gone := os.Stat(p.folder); gone != nil {
				return gone
			}

			return refuse(BadFile, "the file of %s is not in the folder", c.Entry.Name)
		}

		if office.Why(err) != "" {
			return refuse(BadFile, "the file of %s is not what was published: %v", c.Entry.Name, err)
		}

		return err
	}
	defer src.Close()

	sum := sha256.New()

	// One byte more than the entry says is enough to know it is larger.
	err = office.WriteStream(p.into, rel, io.TeeReader(io.LimitReader(src, c.Entry.Size+1), sum), tick, func(written int64) error {
		if written != c.Entry.Size || hex.EncodeToString(sum.Sum(nil)) != c.Entry.SHA256 {
			return refuse(BadFile, "the file of %s is not what was published", c.Entry.Name)
		}

		return nil
	})
	if err != nil {
		return err
	}

	idx := readIndex(p.into)
	idx.Files[rel] = indexed{SHA256: c.Entry.SHA256, Size: c.Entry.Size}

	return writeIndex(p.into, idx)
}

// inMirror reports whether rel is a plain file name in one of the two
// folders of a mirror.
func inMirror(rel string) bool {
	dir, name, ok := strings.Cut(rel, "/")

	return ok && (dir == DocumentsDir || dir == SkillsDir) && office.ValidFileName(name)
}
