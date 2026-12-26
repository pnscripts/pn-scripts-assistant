// Package paths finds where the brain keeps its data.
//
// The rule that shaped this: nothing may hardcode a drive, a mount point or a
// machine. The brain lives on an external disk that can be unplugged and
// reattached at a different path, moved to another computer, or replaced
// entirely — and it has already survived three project renames. So the data
// root is found at run time by looking for a marker file, never by remembering
// a path someone typed once.
package paths

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/finder"
	"runtime"
	"strings"
	"time"
)

// Marker is the file that identifies a directory as a brain data root.
const Marker = ".brain-root.json"

/*
 * Name is what this program's own files and folders are called; LegacyName is
 * what they were called when the program was PN Brain.
 *
 * Everything new is made under Name. Everything that already exists under the
 * old one is still found and still works, for the reason DataFolder gives
 * below: renaming a product must not orphan anybody's brain, or their
 * microphone settings, or the pointer that says which drive their brain is on.
 */
const (
	Name       = "pn-scripts-assistant"
	LegacyName = "pn-brain"
)

/*
 * Env reads one of the program's own environment variables.
 *
 * PN_SCRIPTS_ASSISTANT_<name>, or the PN_BRAIN_<name> it used to be, so a
 * script or a habit from before the rename still does what it did.
 */
func Env(name string) string {
	if v := os.Getenv("PN_SCRIPTS_ASSISTANT_" + name); v != "" {
		return v
	}

	return os.Getenv("PN_BRAIN_" + name)
}

/*
 * MachineFolder is this user's folder for what belongs to the machine rather
 * than to any one brain: downloaded catalogues, the voice-recognition model,
 * recordings kept to diagnose a missed turn. Never inside a brain, because a
 * brain can be moved to a drive and carried away, and these stay.
 */
func MachineFolder() string {
	home, err := account.Home()
	if err != nil {
		return filepath.Join(os.TempDir(), Name)
	}

	return filepath.Join(home, ".local", "share", Name)
}

// HomeRoot is where a brain is made when there is no drive to put it on.
func HomeRoot() string { return filepath.Join(MachineFolder(), "data") }

/*
 * HomeRootHere is the home-folder brain on this machine: the one made before
 * the rename when that is the one there is, otherwise where a new one goes.
 *
 * So setup offering "this computer" names the folder somebody's brain is
 * actually in, not an empty one beside it.
 */
func HomeRootHere() string {
	if _, err := os.Stat(filepath.Join(HomeRoot(), Marker)); err == nil {
		return HomeRoot()
	}

	if legacy := LegacyHomeRoot(); legacy != "" {
		if _, err := os.Stat(filepath.Join(legacy, Marker)); err == nil {
			return legacy
		}
	}

	return HomeRoot()
}

// LegacyHomeRoot is where that was before the rename, and where a brain made
// then still is.
func LegacyHomeRoot() string {
	home, err := account.Home()
	if err != nil {
		return ""
	}

	return filepath.Join(home, ".local", "share", LegacyName)
}

// Root describes a located data root.
type Root struct {
	Path    string `json:"-"`
	ID      string `json:"id"`
	Schema  int    `json:"schema"`
	Created string `json:"created"`

	// Device is the storage the brain was last opened on, as its marker
	// says (deviceid.ID.String; coordinator 14.12.2026 (b)): written by
	// NoteOpened only, compared when this computer has no record of it.
	Device string `json:"device,omitempty"`

	// Borrowed marks a root that was named by PN_SCRIPTS_ASSISTANT_DATA_ROOT for this run
	// only. It must never become what this machine remembers. See Find.
	Borrowed bool `json:"-"`

	/*
	 * MovedFrom is where this same brain was the last time it was opened,
	 * when that is somewhere else.
	 *
	 * The whole point of keeping the brain on a drive is carrying it, and the
	 * drive lands at a different path on every machine — /media/you/LABEL on
	 * one, /Volumes/LABEL on another, E:\ on a third. Everything the brain has
	 * learned about files records where they were, so after the journey those
	 * memories are accurate and useless at the same time: they name real files
	 * by a path that does not exist here.
	 *
	 * Nothing is done about it automatically. It is reported, because rewriting
	 * a thousand memories is not something to do to somebody without asking.
	 */
	MovedFrom string `json:"-"`

	// Chosen says how the brain was found when the note of where it was
	// could not be believed (finder.Decision.Why); empty when it could.
	Chosen string `json:"-"`
}

// DatabasePath is where the SQLite file lives inside a root.
func (r Root) DatabasePath() string { return filepath.Join(r.Path, "brain.sqlite") }

// SearchPaths are the places a drive normally appears, in the order they are
// tried. PN_SCRIPTS_ASSISTANT_DATA_ROOT overrides all of it for anyone who
// wants to be explicit, which includes the tests.
func SearchPaths() []string {
	var out []string

	if extra := Env("SEARCH_PATHS"); extra != "" {
		out = append(out, filepath.SplitList(extra)...)
	}

	// The home folder under the current name, then under the old one — where
	// every brain made on this machine before the rename still lives.
	if _, err := account.Home(); err == nil {
		out = append(out, HomeRoot(), LegacyHomeRoot())
	}

	/*
	 * And wherever this system puts a drive somebody has plugged in.
	 *
	 * The whole point of keeping the brain on an external drive is carrying it
	 * to another computer, and that computer does not have to be running the
	 * same system as this one. Searching only the Linux mount points meant the
	 * drive was invisible on macOS and Windows — where the program would not
	 * report a problem but quietly start a brand new empty brain in the home
	 * folder, with everything that had been learned sitting unread on the disk
	 * plugged into it.
	 */
	out = append(out, mounts()...)

	return out
}

/*
 * mounts is removableMounts, replaceable so a test can describe a machine other
 * than the one it is running on.
 *
 * Without this a test about a drive being absent finds the real drive in this
 * machine's own /media and passes or fails for reasons that have nothing to do
 * with what it is checking.
 */
var mounts = drivesHere

/*
 * drivesHere is removableMounts, except in a test, which is shown none.
 *
 * A test that looks for a brain without saying where would otherwise find
 * the real one on a drive plugged into the computer it runs on, and go on
 * to open it and to write down that it is there.
 */
func drivesHere() []string {
	if bases, said := finder.DrivesSaid(); said {
		var out []string

		for _, base := range bases {
			matches, _ := filepath.Glob(filepath.Join(base, "*"))
			out = append(out, matches...)
		}

		return out
	}

	if _, test := account.InATest(); test {
		return nil
	}

	return removableMounts()
}

/*
 * removableMounts is where each system shows a drive that was plugged in.
 *
 * By convention rather than by asking the system, deliberately: this runs at
 * startup before anything else works, and a glob that finds nothing is a much
 * better failure than a mount-table parser that cannot run.
 */
func removableMounts() []string {
	var out []string

	switch runtime.GOOS {
	case "darwin":
		// Everything except the boot disk appears here, including network
		// shares and disk images.
		matches, _ := filepath.Glob("/Volumes/*")
		out = append(out, matches...)

	case "windows":
		/*
		 * Every letter that answers, which is the only way to ask.
		 *
		 * A drive letter is assigned when the disk is plugged in and is not
		 * predictable — the same stick is D: on one machine and F: on the
		 * next. Twenty-four Stat calls at startup is nothing, and it means the
		 * drive is found wherever it landed.
		 */
		for letter := 'C'; letter <= 'Z'; letter++ {
			root := string(letter) + `:\`

			if _, err := os.Stat(root); err == nil {
				out = append(out, root)
			}
		}

	default:
		// Linux desktops mount removable drives under /media/<user>/<label>
		// and /run/media/<user>/<label>; /mnt is the manual convention. The
		// user is globbed rather than assumed, so a drive written on one
		// machine is still found under somebody else's name on another.
		for _, base := range []string{"/media", "/run/media", "/mnt"} {
			matches, _ := filepath.Glob(filepath.Join(base, "*", "*"))
			out = append(out, matches...)

			direct, _ := filepath.Glob(filepath.Join(base, "*"))
			out = append(out, direct...)
		}
	}

	return out
}

// Find locates an existing data root, or reports that there is none.
func Find() (Root, error) {
	if explicit := Env("DATA_ROOT"); explicit != "" {
		r, err := read(explicit)
		if err != nil {
			return Root{}, err
		}

		/*
		 * Borrowed for this run, and not written down.
		 *
		 * Marked so nothing further up records it as the brain this machine
		 * uses. The variable exists for tests and for anybody who wants to
		 * open a brain once, and both of those are temporary by definition —
		 * but FindOrCreate remembers whatever it found, so one run with the
		 * variable set made a scratch folder the permanent answer for the
		 * whole machine.
		 *
		 * That is not a hypothetical. It happened here, and the symptom is
		 * about as bad as symptoms get: the program opened afterwards with an
		 * empty brain, asking for a name as though it had never been run,
		 * while a thousand facts sat unread on the drive it was ignoring.
		 * Nothing was damaged and nothing said anything was wrong.
		 */
		r.Borrowed = true

		return r, nil
	}

	// A portable copy keeps its brain beside the program and never looks
	// anywhere else: the stick it runs from is the whole installation.
	if dir, ok := PortableRoot(); ok {
		if _, err := os.Stat(filepath.Join(dir, Marker)); err == nil {
			r, err := read(dir)
			if err != nil {
				return Root{}, err
			}

			r.Borrowed = true

			return r, nil
		}

		return Root{}, ErrNotFound
	}

	/*
	 * What was chosen beats what is nearest, when it can be believed.
	 *
	 * The search looks in the home folder before any drive, so on a machine
	 * that had ever run this before, picking a drive in setup did nothing at
	 * all: the folder was created there and then never looked at again,
	 * because the home one kept being found first. Two brains, and the one
	 * somebody explicitly asked for was the one silently ignored.
	 *
	 * Believed only when the place it names is a brain, the brain it names,
	 * and not a copy, not in the trash and not in a temporary folder: on
	 * 08.12.2026 a test run wrote down a folder under /tmp as the place of
	 * a real brain, and the program opened whatever was there from then on.
	 * One more stat than before, and nothing else, when it can.
	 */
	note, trouble := readNote()

	if note != nil {
		if r, ok := believed(*note); ok {
			if err := numbersAgree(r); err != nil {
				return Root{}, err
			}

			return r, nil
		}
	}

	r, err := recoverRoot(note, trouble)
	if err != nil {
		return r, err
	}

	// Owner 14.12.2026: every number must agree before it is opened.
	if err := numbersAgree(r); err != nil {
		return Root{}, err
	}

	return r, nil
}

// believed reads the brain the note names, when it can be believed.
func believed(note finder.Pointer) (Root, bool) {
	if finder.Temporary(note.Path) || finder.InTrash(note.Path) {
		return Root{}, false
	}

	if _, err := os.Stat(filepath.Join(note.Path, finder.CopyMarker)); err == nil {
		return Root{}, false
	}

	r, err := read(note.Path)
	if err != nil || (note.ID != "" && r.ID != note.ID) {
		return Root{}, false
	}

	return r, true
}

/*
 * recoverRoot looks for the brain when the note cannot be believed: in the
 * places a brain is kept (finder.Quick, a few seconds at most), in what
 * this computer found before (the index) and in the search paths, and
 * lets finder.Decide choose (its rules are written there). Nothing is
 * written into anything found.
 */
func recoverRoot(note *finder.Pointer, trouble string) (Root, error) {
	found := Look(context.Background())

	// The brain the note names is looked at too, wherever it is: a
	// temporary folder is not walked, but what the note names is listed.
	if note != nil {
		listed := false

		for _, b := range found {
			listed = listed || filepath.Clean(b.Path) == filepath.Clean(note.Path)
		}

		if !listed {
			if _, err := os.Stat(filepath.Join(note.Path, finder.Marker)); err == nil {
				found = append(found, finder.Inspect(note.Path, KeyFor))
			}
		}
	}

	ix := finder.LoadIndex()

	d := finder.Decide(finder.Situation{Pointer: note, PointerTrouble: trouble, Opened: ix.Opened, Found: found,
		AnotherDrive: func(path string) bool {
			id := ""
			if note != nil && filepath.Clean(note.Path) == filepath.Clean(path) {
				id = note.ID
			}

			for _, o := range ix.Opened {
				if id == "" && filepath.Clean(o.Path) == filepath.Clean(path) {
					id = o.ID
				}
			}

			return AnotherDriveAt(id, path)
		}})

	switch {
	case d.Open != "":
		r, err := read(d.Open)
		if err != nil {
			return Root{}, err
		}

		if d.MovedFrom != "" {
			r.MovedFrom = d.MovedFrom
		}

		r.Chosen = d.Why

		return r, nil

	case d.Away != "":
		return Root{}, &AwayError{Path: d.Away}

	case len(d.Ask) > 0:
		/*
		 * The same brain at the same place on another drive, the drive it
		 * was on out: the drive back under a new name, or a spare cloned
		 * from it. Where the storage's own numbers say which (this
		 * computer's record of the brain, or its marker, strongly the
		 * same storage), that one is opened; otherwise the person is asked
		 * (owner 15.12.2026: found, never guessed).
		 */
		if d.Why == finder.WhyOnAnotherDrive && note != nil {
			var ours []Root

			for _, b := range d.Ask {
				if r, err := read(b.Path); err == nil && sameStorageAsKnown(r) {
					ours = append(ours, r)
				}
			}

			if len(ours) == 1 {
				ours[0].MovedFrom = note.Path
				ours[0].Chosen = d.Why

				return ours[0], nil
			}
		}

		return Root{}, &AskError{Brains: d.Ask, Why: d.Why}
	}

	return Root{}, ErrNotFound
}

/*
 * Look finds every brain in the places a brain is kept: what finder.Quick
 * reaches, the search paths (and the data folders in them), and every
 * brain the index knows of that is still there. Each read without being
 * changed; each folder once.
 */
func Look(ctx context.Context) []finder.Brain {
	var start []finder.Pending

	for _, dir := range SearchPaths() {
		start = append(start, finder.Pending{Path: dir})
	}

	start = append(start, finder.Places()...)

	look := finder.Look(ctx, start, finder.Limits{Depth: finder.QuickDepth, Most: finder.QuickMost,
		Until: time.Now().Add(finder.QuickTime)}, KeyFor)

	seen := map[string]bool{}

	var out []finder.Brain

	for _, b := range look.Brains {
		if !seen[filepath.Clean(b.Path)] {
			seen[filepath.Clean(b.Path)] = true
			out = append(out, b)
		}
	}

	for _, b := range finder.LoadIndex().Brains {
		p := filepath.Clean(b.Path)
		if seen[p] {
			continue
		}

		if _, err := os.Stat(filepath.Join(p, finder.Marker)); err != nil {
			if _, err := os.Stat(filepath.Join(p, finder.CopyMarker)); err != nil {
				continue
			}
		}

		seen[p] = true
		out = append(out, finder.Inspect(p, KeyFor))
	}

	return out
}

/*
 * KeyFor finds a brain's key on this computer, for reading what it means
 * (finder.Brain.Meaning); nil until the program sets it (cmd: the
 * keyring), and nil in a test unless the test sets it.
 */
var KeyFor finder.Keys

/*
 * AskError says there is more than one brain that could be the one, or
 * one that may be opened only when somebody says so (in a temporary
 * folder, the trash, a copy). Nothing was opened and nothing made: the
 * window lists them and the person chooses, or starts a new brain.
 */
type AskError struct {
	Brains []finder.Brain
	Why    string
}

func (e *AskError) Error() string {
	var places []string
	for _, b := range e.Brains {
		places = append(places, b.Path)
	}

	return "which brain to open is for you to say (" + e.Why + "): " + strings.Join(places, ", ")
}

// ErrNotFound means no data root exists yet; the caller decides whether to
// create one, which is a decision that usually belongs to a person.
var ErrNotFound = errors.New("no brain data root found")

func read(dir string) (Root, error) {
	raw, err := os.ReadFile(filepath.Join(dir, Marker))
	if err != nil {
		return Root{}, fmt.Errorf("reading marker in %s: %w", dir, err)
	}

	var r Root

	if err := json.Unmarshal(raw, &r); err != nil {
		return Root{}, fmt.Errorf("parsing marker in %s: %w", dir, err)
	}

	r.Path = dir

	return r, nil
}

/*
 * Choose records where the brain should live from now on.
 *
 * Creating the folder is not choosing it. Setup used to do only the first, so
 * a drive picked on the first step was made and then never used — the search
 * order decided instead, and the search order does not know what anybody
 * asked for.
 */
func Choose(dir string) (Root, error) {
	// A brain that is there already is opened, and What it runs on says to
	// move it.
	if _, err := read(dir); err != nil && account.GoesWithThePackage(dir) {
		return Root{}, account.ErrGoesWithThePackage
	}

	r, err := Create(dir)
	if err != nil {
		return Root{}, err
	}

	// A portable copy choosing its own folder is not this machine's choice.
	if portable, ok := PortableRoot(); ok && filepath.Clean(portable) == filepath.Clean(dir) {
		r.Borrowed = true

		return r, nil
	}

	Remember(r)

	// The person's choice is what this computer knows of it from now on.
	acceptAt(dir)

	return r, nil
}

// Create marks dir as a data root, creating it if needed.
func Create(dir string) (Root, error) {
	account.Guard(dir)

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Root{}, fmt.Errorf("creating %s: %w", dir, err)
	}

	if existing, err := read(dir); err == nil {
		return existing, nil
	} else if _, statErr := os.Stat(filepath.Join(dir, Marker)); statErr == nil {
		// A marker that is there and cannot be read is a brain's: never
		// replaced by a new one with another id (review 6).
		return Root{}, fmt.Errorf("the marker in %s cannot be read, and is left as it is: %w", dir, err)
	}

	r := Root{
		Path:    dir,
		ID:      fmt.Sprintf("%d", time.Now().UnixNano()),
		Schema:  1,
		Created: time.Now().UTC().Format(time.RFC3339),
	}

	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return Root{}, err
	}

	if err := os.WriteFile(filepath.Join(dir, Marker), raw, 0o644); err != nil {
		return Root{}, fmt.Errorf("writing marker: %w", err)
	}

	return r, nil
}

// FindOrCreate locates a root, falling back to the per-user directory.
//
// The fallback is deliberately the user's own home rather than a prompt: a
// brain that refuses to start because no drive is attached is worse than one
// that starts small and can be moved later.
func FindOrCreate() (Root, error) {
	if r, err := Find(); err == nil {
		/*
		 * Noticed before it is written down, because writing it down is what
		 * destroys the evidence.
		 *
		 * The same brain — same id — found somewhere other than where this
		 * machine last saw it means the drive has travelled.
		 */
		if was, id, ok := lastKnown(); ok && id != "" && id == r.ID && was != r.Path {
			r.MovedFrom = was
		}

		Remember(r)

		return r, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Root{}, err
	}

	/*
	 * Finding nothing means one of two opposite things.
	 *
	 * It means "first run" on a machine that has never had this, and it means
	 * "the drive is not plugged in" on a machine that has. They were treated
	 * as the same, so starting without the drive did what a first run does and
	 * created a new empty brain — and the only symptom of losing everything
	 * you had was that it introduced itself.
	 *
	 * The difference is knowable: if this machine has seen a brain before, it
	 * is remembered. Nothing is created over the top of that; the caller is
	 * told where the brain went instead.
	 */
	// A portable copy starts its own brain beside itself, whatever this
	// machine remembers, and does not write itself into this machine's memory.
	if dir, ok := PortableRoot(); ok {
		r, err := Create(dir)
		r.Borrowed = true

		return r, err
	}

	/*
	 * Find said there is no brain anywhere and none this computer used is
	 * missing (finder.Decide: a brain whose note is not temporary and is
	 * found nowhere is away, and Find said so). A new brain may be made.
	 */
	if _, err := account.Home(); err != nil {
		return Root{}, err
	}

	created, err := Create(HomeRoot())
	if err == nil {
		Remember(created)
	}

	return created, err
}

/*
 * AwayError says the brain is somewhere this machine cannot currently reach.
 *
 * Its own type because the caller has to do something specific with it —
 * naming the drive somebody needs to plug in is the entire value, and a
 * flattened string would lose it.
 */
type AwayError struct{ Path string }

func (e *AwayError) Error() string {
	return "the brain is kept at " + e.Path + ", which is not available right now"
}

// pointerFile records the last root that was actually used on this machine.
func pointerFile() (string, error) {
	dir, err := account.ConfigDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, Name, "last-root.json"), nil
}

// legacyPointerFile is where that was written before the rename. Still read,
// because it is the only record of which drive somebody's brain is on.
func legacyPointerFile() (string, error) {
	dir, err := account.ConfigDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, LegacyName, "last-root.json"), nil
}

/*
 * Remember notes where the brain was, so its absence can be told from its
 * never having existed.
 *
 * Best effort on purpose: failing to write this must never stop the program
 * starting. The cost of losing it is that one future start mistakes a missing
 * drive for a first run, which is the behaviour that existed anyway.
 */
func Remember(r Root) {
	/*
	 * Except a root that was only borrowed for this run.
	 *
	 * Refused here as well as at the call sites, because there is one pointer
	 * file for the whole machine and everything about somebody's brain hangs
	 * off it. A guard that has to be remembered at each caller is a guard that
	 * gets forgotten at the next one.
	 */
	if r.Borrowed {
		return
	}

	path, err := pointerFile()
	if err != nil {
		return
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}

	body, err := json.Marshal(map[string]string{"path": r.Path, "id": r.ID})
	if err != nil {
		return
	}

	// Kept before it is replaced, so a change made by itself can be
	// undone (Undo, `pn-scripts-assistant where --undo`).
	if old, err := os.ReadFile(path); err == nil && string(old) != string(body) {
		keepNote(old, "replaced by "+r.Path)
	}

	if finder.WriteFileAtomic(path, body, 0o600) != nil {
		return
	}

	_ = finder.UpdateIndex(func(ix *finder.Index) {
		ix.NoteOpened(finder.Opened{ID: r.ID, Path: r.Path, At: time.Now()})
	})

	// Written under the new name, so the old copy is only a way to disagree
	// with it later. Its folder goes too, when that leaves it empty.
	if legacy, err := legacyPointerFile(); err == nil {
		_ = os.Remove(legacy)
		_ = os.Remove(filepath.Dir(legacy))
	}
}

// LastKnown reports the root this machine used before, when that place is not
// there any more. A remembered root that still exists is not interesting: Find
// would have returned it.
func LastKnown() (string, bool) {
	path, _, ok := lastKnown()

	return path, ok
}

// lastKnown is the whole of what was written down: where, and which brain.
//
// The identity matters for telling two situations apart that look identical
// from the path alone — the same brain arriving at a new mount point, and a
// different brain being opened deliberately.
func lastKnown() (path, id string, ok bool) {
	note, _ := readNote()
	if note == nil {
		return "", "", false
	}

	return note.Path, note.ID, true
}

// readNote reads the note of where the brain was (or the one from before
// the rename), and why it could not when it could not.
func readNote() (*finder.Pointer, string) {
	file, err := pointerFile()
	if err != nil {
		return nil, err.Error()
	}

	raw, err := os.ReadFile(file)
	if err != nil {
		// Not written under the new name yet: the one from before the rename.
		legacy, lerr := legacyPointerFile()
		if lerr != nil {
			return nil, ""
		}

		if raw, err = os.ReadFile(legacy); err != nil {
			return nil, ""
		}
	}

	note, err := finder.ParsePointer(raw)
	if err != nil {
		return nil, err.Error()
	}

	return &note, ""
}

/*
 * Forget drops the pointer, for somebody who has decided to start again.
 *
 * Without this the refusal is permanent: a drive that is genuinely gone would
 * block every future start with an offer to plug in something that no longer
 * exists.
 */
func Forget() {
	if path, err := pointerFile(); err == nil {
		_ = os.Remove(path)
	}

	if legacy, err := legacyPointerFile(); err == nil {
		_ = os.Remove(legacy)
	}

	// And the brains opened before: without this, a brain somebody said is
	// gone would still be waited for, by what the index remembers.
	_ = finder.UpdateIndex(func(ix *finder.Index) { ix.Opened = nil })
}

/*
 * DataFolder is what a new data folder is called; Legacy is what old ones were.
 *
 * The program was called PN Brain and its folder said so. Renaming the product
 * must not orphan anybody's brain, so the old name is still recognised — a
 * folder that already exists keeps working under whatever it was called, and
 * only new ones get the new name.
 *
 * The marker file inside is what actually identifies a root, so this list is a
 * convenience for finding one on a drive rather than the thing that decides.
 */
const (
	DataFolder = "PN-SCRIPTS-ASSISTANT-DATA"
	LegacyData = "PN-BRAIN-DATA"
)

// DataFolderIn is where a data root might sit inside a directory, newest name
// first so a machine with both prefers the current one.
func DataFolderIn(dir string) []string {
	return []string{
		filepath.Join(dir, DataFolder),
		filepath.Join(dir, LegacyData),
	}
}

/*
 * Portable mode: the program and its brain in one folder, no installation.
 *
 * A folder holding the program next to a file named PORTABLE (any contents),
 * or next to a PN-SCRIPTS-ASSISTANT-DATA folder that already holds a brain,
 * is a portable copy. Its brain lives in that data folder, is found before
 * anything this machine remembers, and is treated like a borrowed root: the
 * machine's pointer file is never written, so unplugging the stick leaves
 * nothing behind and the installed copy, if there is one, keeps its own brain.
 */
const PortableFlag = "PORTABLE"

// executable is os.Executable, replaceable so a test can place the program.
var executable = os.Executable

// PortableRoot is the data folder of a portable copy, and whether this is one.
func PortableRoot() (string, bool) {
	exe, err := executable()
	if err != nil {
		return "", false
	}

	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	dir := filepath.Dir(exe)
	data := filepath.Join(dir, DataFolder)

	if _, err := os.Stat(filepath.Join(dir, PortableFlag)); err == nil {
		return data, true
	}

	if _, err := os.Stat(filepath.Join(data, Marker)); err == nil {
		return data, true
	}

	return "", false
}
