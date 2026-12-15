package finder

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Situation is everything a start knows when it has to choose a brain.
type Situation struct {
	// Pointer is the note of where the brain was; nil when there is none
	// or it could not be read (PointerTrouble says why).
	Pointer        *Pointer
	PointerTrouble string

	// Opened is what this computer opened before, newest first (Index).
	Opened []Opened

	// Found is every brain found now, inspected.
	Found []Brain

	// AnotherDrive reports that the drive a path is on is plugged in and
	// known by its numbers to be another storage than the brain's: the
	// brain's drive is away (review 17.2). Nil: never known.
	AnotherDrive func(path string) bool
}

// Decision is which brain to open, or why none.
type Decision struct {
	// Open is the folder of the brain to open; empty when none is.
	Open string
	ID   string

	// Why says in a few words how it was chosen, for the log and the
	// record ("the note", "the same brain, moved", "the only brain with
	// anything in it").
	Why string

	// MovedFrom is where the note said the same brain was, when it was
	// found somewhere else.
	MovedFrom string

	// Repoint is true when the note must be written again (the choice is
	// not what it says).
	Repoint bool

	// Away is the place of a brain on a drive that is not plugged in:
	// nothing is opened and nothing is made while it is away.
	Away string

	// Ask is the brains a person has to choose between, when choosing
	// would be a guess.
	Ask []Brain

	// New is true when there is no brain anywhere and none was ever
	// opened that is not accounted for: a new one may be made.
	New bool
}

/*
 * WhyOnAnotherDrive is the ask when the same brain is at the same place on
 * another drive while the drive it was on is out: the drive back under a
 * new name, or a spare cloned from it. Decide cannot tell the two apart;
 * the numbers of the storage can (paths: opened by itself only when they
 * agree with what this computer knows of the brain, strongly).
 */
/*
 * WhyDriveAwayCopyElsewhere is the ask when the brain's drive is away (out,
 * or another drive in its place) and the same brain is found elsewhere (a
 * copy, a backup): never opened by itself, never waited for in silence
 * (coordinator 15.12.2026, review 19.3). The person says which, or plugs
 * the drive in.
 */
const WhyDriveAwayCopyElsewhere = "its drive is not plugged in, and the same brain is elsewhere"

const WhyOnAnotherDrive = "the same brain on another drive, while the drive it was on is not plugged in"

/*
 * Decide chooses the brain to open. The rules, in order:
 *
 *  1. The note names a brain that is there, is the brain the note says
 *     (same id), is not a copy, not in the trash and not in a temporary
 *     folder: that one.
 *  2. The brain the note names (by id), or failing a note that can be
 *     believed the brain this computer opened last, found somewhere else: that one, moved. Of two
 *     folders holding it, one whose name says backup is never taken for
 *     the brain; of two that hold the same thing, the newer; of two that
 *     have grown apart, neither: asked.
 *  3. The note names a place on a drive that is not plugged in: away,
 *     unless the same brain is at the same place on another drive (the
 *     drive back under a new name, or a spare cloned from it): asked.
 *     Nothing is opened and nothing made while it is (the window says
 *     so, and lists the other brains found).
 *  4. Of the ordinary brains with something in them: one brain (copies of
 *     it counted once) is opened, unless this computer used another brain
 *     that is now nowhere; two different brains are asked about, because
 *     opening one would be a guess about whose they are.
 *  5. A brain with something in it that is not ordinary (a temporary
 *     folder, the trash, a copy): asked, never opened by itself, and
 *     never a new brain made over it unasked.
 *  6. The note names a place that is not temporary and its brain is
 *     nowhere: away, as in 3 (the person says whether it is gone).
 *  7. Only empty brains: the first in the order they were found (the home
 *     folder before drives).
 *  8. Nothing: a new brain may be made.
 */
func Decide(s Situation) Decision {
	byPath := map[string]Brain{}
	for _, b := range s.Found {
		byPath[filepath.Clean(b.Path)] = b
	}

	// 1. The note, when it can be believed.
	if p := s.Pointer; p != nil {
		if b, ok := byPath[filepath.Clean(p.Path)]; ok && b.Ordinary() && (p.ID == "" || p.ID == b.ID) {
			return Decision{Open: b.Path, ID: b.ID, Why: "the note"}
		}
	}

	// Where this computer last had its brain: the note, or (a note in a
	// temporary folder, or none) the brain opened last.
	want, wasAt := "", ""
	if p := s.Pointer; p != nil && !Temporary(p.Path) {
		want, wasAt = p.ID, p.Path
	} else {
		for _, o := range s.Opened {
			if !Temporary(o.Path) {
				want, wasAt = o.ID, o.Path

				break
			}
		}
	}

	/*
	 * 2. and 3. The same brain, wherever it went; never a backup of it by
	 *    itself. When the drive it was on is not plugged in, only the same
	 *    place on another drive is it (the drive back under a new name:
	 *    USB1 for USB, F: for E:); a copy or a backup of it elsewhere
	 *    would be taken for it, and what the drive holds since is the
	 *    person's, so nothing else is opened in its place: away.
	 */
	away := wasAt != "" && (OnADriveThatIsAway(wasAt) || (s.AnotherDrive != nil && want != "" && s.AnotherDrive(wasAt)))

	if want != "" {
		var same []Brain

		for _, b := range s.Found {
			if b.ID == want && b.Ordinary() && (!away || samePlaceOnADrive(b.Path, wasAt)) {
				same = append(same, b)
			}
		}

		/*
		 * The same place on another drive while the drive it was on is
		 * out: the drive back under a new name, or a spare cloned from it
		 * (same id, same place). Only the person can tell the two apart
		 * (review 3.1): asked, never opened by itself.
		 */
		if away && len(same) > 0 {
			return Decision{Ask: sortedByChange(same), Why: WhyOnAnotherDrive}
		}

		if d, ok := oneOf(same); ok {
			d.Why = "the same brain, moved"
			if filepath.Clean(wasAt) != filepath.Clean(d.Open) {
				d.MovedFrom = wasAt
			}

			d.Repoint = true

			return d
		} else if len(same) > 0 && !away {
			return Decision{Ask: sortedByChange(same), Why: whyNotOne(same)}
		}
	}

	if away {
		/*
		 * The same brain elsewhere (a copy, a backup, in the trash or a
		 * temporary folder, or one that could not be read fully): asked,
		 * never opened by itself and never waited for in silence (review
		 * 19.3, 20.1). The window offers to open only those that can be
		 * opened as they are, and says of the others what to do.
		 */
		var elsewhere []Brain

		for _, b := range s.Found {
			if want != "" && b.ID == want {
				elsewhere = append(elsewhere, b)
			}
		}

		if len(elsewhere) > 0 {
			return Decision{Ask: sortedByChange(elsewhere), Why: WhyDriveAwayCopyElsewhere}
		}

		return Decision{Away: wasAt, Why: "its drive is not plugged in"}
	}

	// 4. Ordinary brains with something in them.
	var full, strange []Brain

	for _, b := range s.Found {
		switch {
		case b.Ordinary() && !b.Empty():
			full = append(full, b)
		case !b.Ordinary() && !b.Empty():
			strange = append(strange, b)
		}
	}

	// Brains by id; one whose marker has none (written by a release
	// before ids, or by hand) is a brain of its own, by its place.
	ids := map[string][]Brain{}
	for _, b := range full {
		key := b.ID
		if key == "" {
			key = "\x00" + b.Path
		}

		ids[key] = append(ids[key], b)
	}

	switch len(ids) {
	case 1:
		for id, same := range ids {
			// The brain this computer knew is nowhere, and this one is
			// another: whose it is, is for a person to say.
			if want != "" && id != want {
				return Decision{Ask: append(sortedByChange(full), sortedByChange(strange)...),
					Why: "the brain this computer used is not found, and another is"}
			}

			if d, ok := oneOf(same); ok {
				d.Why = "the only brain with anything in it"
				d.Repoint = true

				return d
			}

			return Decision{Ask: same, Why: whyNotOne(same)}
		}

	default:
		if len(ids) > 1 {
			return Decision{Ask: append(sortedByChange(full), sortedByChange(strange)...), Why: "more than one brain"}
		}
	}

	// 5. Something only in a place a brain is not kept.
	if len(strange) > 0 {
		return Decision{Ask: sortedByChange(strange), Why: "a brain only in a temporary folder, the trash or a copy"}
	}

	/*
	 * 6. The note names a place that is not temporary, and the brain it
	 *    names is nowhere: it is away (gone or on a drive this computer
	 *    does not know as one). Nothing is opened over it and nothing
	 *    made: the window says where it was, and the person says whether
	 *    it is gone for good.
	 */
	if wasAt != "" {
		if b, ok := byPath[filepath.Clean(wasAt)]; !ok || (want != "" && b.ID != want) {
			return Decision{Away: wasAt, Why: "the brain the note names is nowhere"}
		}
	}

	// 7. Empty brains.
	for _, b := range s.Found {
		if b.Ordinary() {
			return Decision{Open: b.Path, ID: b.ID, Why: "an empty brain that was there", Repoint: true}
		}
	}

	// 8. Nothing at all.
	return Decision{New: true, Why: "no brain anywhere"}
}

/*
 * oneOf picks the brain among folders holding the same one: the only
 * folder; or, of several, the only one whose name does not say backup;
 * or, when all hold the same thing (Content), the newest. Not ok when
 * they hold different things and more than one could be the brain.
 */
func oneOf(same []Brain) (Decision, bool) {
	if len(same) == 0 {
		return Decision{}, false
	}

	var live []Brain

	for _, b := range same {
		if !b.Backup {
			live = append(live, b)
		}
	}

	if len(live) == 1 {
		return Decision{Open: live[0].Path, ID: live[0].ID}, true
	}

	// Only backups: none of them is the brain by itself.
	if len(live) == 0 {
		return Decision{}, false
	}

	for _, b := range live[1:] {
		if b.Content == "" || b.Content != live[0].Content {
			return Decision{}, false
		}
	}

	newest := sortedByChange(live)[0]

	return Decision{Open: newest.Path, ID: newest.ID}, true
}

// whyNotOne says why folders holding one brain were not opened.
func whyNotOne(same []Brain) string {
	for _, b := range same {
		if !b.Backup {
			return "the same brain in two places that have grown apart"
		}
	}

	return "only a folder named as a backup holds the brain"
}

/*
 * samePlaceOnADrive reports whether path is where was would be on another
 * drive: both on removable drives, at the same place inside each.
 */
func samePlaceOnADrive(path, was string) bool {
	d1, ok1 := DriveOf(path)
	d2, ok2 := DriveOf(was)

	if !ok1 || !ok2 {
		return false
	}

	r1, err1 := filepath.Rel(d1, filepath.Clean(path))
	r2, err2 := filepath.Rel(d2, filepath.Clean(was))

	return err1 == nil && err2 == nil && filepath.ToSlash(r1) == filepath.ToSlash(r2)
}

func sortedByChange(list []Brain) []Brain {
	out := append([]Brain{}, list...)

	sort.SliceStable(out, func(i, j int) bool { return out[i].LastChange.After(out[j].LastChange) })

	return out
}

/*
 * MountedAt reports whether a storage is mounted at a drive's own folder
 * (mountedAt, by system). A variable for the tests that lay drives out as
 * plain folders, as TemporaryBases.
 */
var MountedAt = mountedAt

/*
 * OnADriveThatIsAway reports whether a path is on a removable drive that
 * is not there: under a place drives appear (/media, /run/media, /mnt,
 * /Volumes, a drive letter other than the system's), and the drive's own
 * folder missing, or empty with no storage mounted at it (an unmounted
 * drive often leaves its mount point behind, empty).
 *
 * A drive plugged in and empty is there (soak 12h-2, 15.12.2026): a brain
 * copied off it and deleted there leaves it empty, and taken for a drive
 * pulled out, the brain was waited for while the drive was in.
 */
func OnADriveThatIsAway(path string) bool {
	drive, ok := DriveOf(path)
	if !ok {
		return false
	}

	entries, err := os.ReadDir(drive)
	if err != nil {
		return true
	}

	return len(entries) == 0 && !MountedAt(drive)
}

/*
 * DriveOf is the folder a removable drive is mounted at, for a path on
 * one: /media/<user>/<label>, /run/media/<user>/<label>, /mnt/<name>,
 * /Volumes/<name>, or a drive letter.
 */
func DriveOf(path string) (string, bool) {
	path = filepath.Clean(path)

	// Folders named as where drives appear (DrivesSaid): a drive is each
	// folder in one.
	if bases, said := DrivesSaid(); said {
		for _, base := range bases {
			if rel, err := filepath.Rel(base, path); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				return filepath.Join(base, strings.Split(filepath.ToSlash(rel), "/")[0]), true
			}
		}
	}

	if runtime.GOOS == "windows" {
		v := filepath.VolumeName(path)
		if v == "" || strings.EqualFold(v, os.Getenv("SystemDrive")) {
			return "", false
		}

		return v + `\`, true
	}

	parts := strings.Split(path, "/")

	switch {
	case len(parts) >= 4 && parts[1] == "media":
		return "/" + filepath.Join(parts[1:4]...), true
	case len(parts) >= 5 && parts[1] == "run" && parts[2] == "media":
		return "/" + filepath.Join(parts[1:5]...), true
	case len(parts) >= 3 && (parts[1] == "mnt" || parts[1] == "Volumes"):
		return "/" + filepath.Join(parts[1:3]...), true
	}

	return "", false
}
