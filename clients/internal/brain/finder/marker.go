/*
 * Package finder finds every brain on this computer, and what else belongs
 * to the assistant wherever it went: copies, skills, settings and older
 * data. It decides which brain to open when the note of where the brain
 * was cannot be trusted, and it never writes into anything it finds.
 *
 * Why it exists: on 08.12.2026 a test run wrote down a folder under /tmp
 * as the place of a real person's brain. The program trusted the note,
 * and nothing looked any further. A brain can be on a drive, in the home
 * folder, under the name the program had before, moved by hand, or copied
 * as a backup; the note can be missing, broken, or name a place that is
 * temporary or gone. The program has to find the right one by itself,
 * tell a copy from the brain, and ask only when two different brains
 * could both be the one.
 *
 * Everything here reads. A brain's database is opened without a lock and
 * without the right to write (store.OpenToLook); a marker is parsed by
 * hand-written rules that a fuzz test holds to; a walk never follows a
 * link and never visits a folder twice.
 */
package finder

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Marker is the file that makes a folder a brain. paths.Marker is the
// same name; a test holds the two together.
const Marker = ".brain-root.json"

// CopyMarker is the file that makes a folder a copy of a brain (package
// copies): never opened as the brain without a person choosing it.
const CopyMarker = ".brain-copy.json"

// Database is the brain's database file inside its folder.
const Database = "brain.sqlite"

// DataFolders are the names a brain's folder has on a drive, newest first.
var DataFolders = []string{"PN-SCRIPTS-ASSISTANT-DATA", "PN-BRAIN-DATA"}

// MostMarkerBytes is as large as a marker or a pointer may be. Both are a
// few dozen bytes when the program writes them; anything bigger is not
// one, and is not read into memory to find out.
const MostMarkerBytes = 64 << 10

// BrainMark is what a brain's marker says about it.
type BrainMark struct {
	ID      string
	Schema  int
	Created time.Time
}

// Pointer is what the machine noted about where the brain was.
type Pointer struct {
	Path string
	ID   string
}

var (
	errTooLarge = errors.New("larger than a marker can be")
	errNotUTF8  = errors.New("not text")
)

/*
 * ParseMarker reads a brain's marker. Strict where it matters (an id that
 * is a short run of letters, digits, dashes and underscores, because the
 * id is compared, written into a file name of the keyring and shown) and
 * lenient where an older release wrote less (no schema, no date, and no
 * id at all: a marker of "{}" is still a brain, as it always was to the
 * program; it is told apart from others by its place, never by an id).
 */
func ParseMarker(raw []byte) (BrainMark, error) {
	fields, err := object(raw)
	if err != nil {
		return BrainMark{}, err
	}

	var m BrainMark

	if raw, named := fields["id"]; named {
		id, ok := raw.(string)
		if !ok {
			return BrainMark{}, errors.New("the marker's id is not text")
		}

		if err := checkID(id); err != nil {
			return BrainMark{}, err
		}

		m.ID = id
	}

	if s, ok := fields["schema"]; ok && s != nil {
		n, ok := s.(json.Number)
		if !ok {
			return BrainMark{}, errors.New("the marker's schema is not a number")
		}

		v, err := n.Int64()
		if err != nil || v < 0 || v > 1_000_000 {
			return BrainMark{}, fmt.Errorf("the marker's schema %q is not a small whole number", n)
		}

		m.Schema = int(v)
	}

	if c, ok := fields["created"].(string); ok && c != "" {
		if at, err := time.Parse(time.RFC3339, c); err == nil {
			m.Created = at
		}
	}

	return m, nil
}

/*
 * ParsePointer reads the note of where the brain was. The path must be a
 * whole path with nothing in it a file system would refuse; the id may be
 * missing (releases before 0.7 wrote none) but when it is there it is an
 * id.
 */
func ParsePointer(raw []byte) (Pointer, error) {
	fields, err := object(raw)
	if err != nil {
		return Pointer{}, err
	}

	path, ok := fields["path"].(string)
	if !ok || path == "" {
		return Pointer{}, errors.New("the note names no place")
	}

	if strings.ContainsRune(path, 0) || len(path) > 4096 || !filepath.IsAbs(path) {
		return Pointer{}, errors.New("the note's place is not a whole path")
	}

	p := Pointer{Path: filepath.Clean(path)}

	if id, ok := fields["id"].(string); ok && id != "" {
		if err := checkID(id); err != nil {
			return Pointer{}, err
		}

		p.ID = id
	}

	return p, nil
}

// object reads one JSON object whose values are kept as they are written
// (numbers as numbers, not floats), and refuses anything after it.
func object(raw []byte) (map[string]any, error) {
	if len(raw) > MostMarkerBytes {
		return nil, errTooLarge
	}

	if !utf8.Valid(raw) {
		return nil, errNotUTF8
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	var fields map[string]any
	if err := dec.Decode(&fields); err != nil {
		return nil, fmt.Errorf("not a marker: %w", err)
	}

	if fields == nil {
		return nil, errors.New("not a marker: empty")
	}

	if dec.More() {
		return nil, errors.New("not a marker: more after it")
	}

	return fields, nil
}

func checkID(id string) error {
	if id == "" || len(id) > 64 {
		return fmt.Errorf("the id %q is not an id", clip(id))
	}

	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_') {
			return fmt.Errorf("the id %q is not an id", clip(id))
		}
	}

	return nil
}

func clip(s string) string {
	if len(s) > 24 {
		return s[:24] + "…"
	}

	return s
}
