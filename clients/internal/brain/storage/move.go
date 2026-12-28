package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// MoveReport describes what a move did.
type MoveReport struct {
	From       string
	To         string
	Files      int
	Bytes      int64
	Verified   int
	SourceKept bool
}

// Move relocates the brain's data to another drive.
//
// Moving rather than splitting is deliberate. The data could be spread across
// drives, but then the brain only works when every one of them is attached, and
// a missing drive is a corrupt brain rather than a smaller one. A brain that
// lives on exactly one drive at a time can be carried, backed up and reasoned
// about, and that is worth more than squeezing two drives together.
//
// The order is copy, verify, then remove — never rename or move-and-hope. A
// rename across filesystems is a copy and a delete with no verification
// between them, and the failure mode is a half-written brain and no original.
// Nothing is deleted from the source until every byte has been read back from
// the destination and checked.
//
// progress is called with each file as it is copied; nil is fine.
func Move(from, to string, keepSource bool, progress func(path string, done, total int)) (MoveReport, error) {
	return MoveHeld(from, to, keepSource, progress, nil)
}

/*
 * MoveHeld is Move for a brain the caller holds (its running lock, so the
 * program cannot open it during the move): once every file is copied and
 * read back, the original is emptied except the lock, then beforeRemove
 * lets go of what the caller holds (and may note the new place), then
 * the lock file and the folder go. On Windows a file held open is not
 * removed. Kept, beforeRemove is called before it returns.
 */
func MoveHeld(from, to string, keepSource bool, progress func(path string, done, total int), beforeRemove func() error) (MoveReport, error) {
	return MoveNoted(from, to, keepSource, progress, nil, beforeRemove)
}

// MoveNoted is MoveHeld calling noted as soon as the copy is whole and read
// back, before anything of the original goes: a power cut after that finds
// the new place written down.
func MoveNoted(from, to string, keepSource bool, progress func(path string, done, total int), noted func(), beforeRemove func() error) (MoveReport, error) {
	rep := MoveReport{From: from, To: to, SourceKept: keepSource}

	p, err := plan(from, to, keepSource)
	rep.Files, rep.Bytes = len(p.files), p.bytes

	if err != nil {
		return rep, err
	}

	absFrom, absTo, link := p.from, p.to, p.link

	if err := copyAll(absFrom, absTo, p.files, p.links, &rep, progress); err != nil {
		return rep, err
	}

	if noted != nil {
		noted()
	}

	/*
	 * Held, the original is emptied while it is still held, all but the
	 * lock itself, so a program that starts meanwhile cannot open it half
	 * removed (review 18.1); then let go, then the lock and the folder.
	 */
	if !keepSource && beforeRemove != nil {
		entries, err := os.ReadDir(absFrom)
		if err != nil {
			return rep, fmt.Errorf("the brain is safely at %s, but %s could not be read to remove it: %w", absTo, absFrom, err)
		}

		for _, e := range entries {
			if e.Name() == RunningLock {
				continue
			}

			if err := os.RemoveAll(filepath.Join(absFrom, e.Name())); err != nil {
				return rep, fmt.Errorf(
					"the brain is safely at %s, but %s is only partly removed (what is left can be deleted): %w",
					absTo, absFrom, err)
			}
		}
	}

	if beforeRemove != nil {
		if err := beforeRemove(); err != nil {
			if keepSource {
				return rep, fmt.Errorf("the brain is copied to %s and checked, and %s is kept: %w", absTo, absFrom, err)
			}

			return rep, fmt.Errorf("the brain is safely at %s, but %s could not be removed: %w", absTo, absFrom, err)
		}
	}

	if keepSource {
		return rep, nil
	}

	err = os.RemoveAll(absFrom)
	if err == nil && link != absFrom {
		// The link that named it, when it was itself one.
		if info, lerr := os.Lstat(link); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			err = os.Remove(link)
		}
	}

	if err != nil {
		// The move succeeded; only the cleanup failed. Say exactly that, so
		// nobody concludes their brain is gone.
		return rep, fmt.Errorf(
			"the brain is safely at %s, but %s could not be removed: %w", absTo, absFrom, err)
	}

	return rep, nil
}

// Why a move is refused before anything is touched.
var (
	ErrIntoItself = errors.New("the new folder is inside the brain")
	ErrInTheWay   = errors.New("the new folder has files of the same names")
	ErrNoRoom     = errors.New("there is not enough room")
	ErrLeadsOut   = errors.New("a link in the brain leads out of it")
)

type refusal struct {
	kind error
	said string
}

func (r refusal) Error() string { return r.said }
func (r refusal) Unwrap() error { return r.kind }

func refuse(kind error, format string, args ...any) error {
	return refusal{kind, fmt.Sprintf(format, args...)}
}

// planned is a move that may be made: the real folders, the name of the old
// one when that is a link, and what is carried.
type planned struct {
	from, to, link string
	files          []string
	links          map[string]string
	bytes          int64
}

// CanMove is why a brain cannot be moved to a folder, or nil. Nothing is
// written.
func CanMove(from, to string) error {
	_, err := plan(from, to, false)

	return err
}

func plan(from, to string, keepSource bool) (p planned, err error) {
	if from == "" || to == "" {
		return p, fmt.Errorf("both a source and a destination are needed")
	}

	absFrom, err := filepath.Abs(from)
	if err != nil {
		return p, err
	}

	absTo, err := filepath.Abs(to)
	if err != nil {
		return p, err
	}

	if absFrom == absTo {
		return p, fmt.Errorf("the brain is already at %s", absTo)
	}

	// Copying a directory into itself would recurse until the disk filled.
	if strings.HasPrefix(absTo+string(filepath.Separator), absFrom+string(filepath.Separator)) {
		return p, refuse(ErrIntoItself, "cannot move %s into itself (%s)", absFrom, absTo)
	}

	/*
	 * The folder itself, when the place named is a link to it (its data on
	 * another disk). Through the link nothing was found to copy, nothing
	 * failed the check, and the real folder was then emptied (review of
	 * 2.0.8). And "into itself" is asked of the folders, not of how they are
	 * written: through a link, or in other letters on Windows, a folder
	 * inside the brain was filled and removed with it.
	 */
	link := absFrom

	if absFrom, err = filepath.EvalSymlinks(absFrom); err != nil {
		return p, err
	}

	files, total, err := inventory(absFrom)
	if err != nil {
		return p, err
	}

	// Last, so a copy cut short is never found as a brain.
	if files = markerLast(files); len(files) == 0 || files[len(files)-1] != marker {
		return p, fmt.Errorf("there is no brain in %s", absFrom)
	}

	if back, err := landsBack(absFrom, absTo, files); err != nil {
		return p, err
	} else if back != "" {
		return p, refuse(ErrIntoItself, "cannot move %s into itself (%s)", absFrom, filepath.Join(absTo, back))
	}

	links, out, err := linksIn(absFrom)
	if err != nil {
		return p, err
	}

	// Gone with the original, and what is behind it would belong to nothing:
	// it could be the database itself. A copy would be without it.
	if len(out) > 0 {
		return p, refuse(ErrLeadsOut, "%s leads out of the brain, and what is behind it would not be moved; "+
			"put the file or folder itself there first", filepath.Join(absFrom, out[0]))
	}

	// Refuse to write into a directory that already holds a brain: merging two
	// would silently mix two histories.
	if _, err := os.Stat(filepath.Join(absTo, marker)); err == nil {
		return p, fmt.Errorf("%s already holds a brain; choose an empty folder", absTo)
	}

	// Marked as a copy: no brain is ever opened there.
	if _, err := os.Stat(filepath.Join(absTo, copyMarker)); err == nil {
		return p, refuse(ErrInTheWay, "%s is marked as a copy of a brain; choose an empty folder", absTo)
	}

	// Nothing there is written over: it is somebody's, or a link that leads
	// back here. It is also what lets a move cut short take its copies back.
	for _, rel := range slices.Concat(files, slices.Sorted(maps.Keys(links))) {
		if _, err := os.Lstat(filepath.Join(absTo, rel)); err == nil {
			return p, refuse(ErrInTheWay, "%s already has %s; choose an empty folder", absTo, rel)
		}
	}

	// Refuse before starting rather than filling the destination and failing
	// part-way. The margin covers the filesystem's own overhead.
	if free, known := freeIn(absTo); known && uint64(total)+(256<<20) > free {
		return p, refuse(ErrNoRoom,
			"not enough room: %s needs %.1fGB and %s has %.1fGB free",
			absFrom, float64(total)/(1<<30), absTo, float64(free)/(1<<30))
	}

	return planned{from: absFrom, to: absTo, link: link, files: files, links: links, bytes: total}, nil
}

// RunningLock is the name of the running program's lock in a brain
// (server.LockName, which this package cannot import).
const RunningLock = ".brain-running"

// marker is the file that makes a folder a brain (paths.Marker, which this
// package cannot import).
const marker = ".brain-root.json"

// markerLast is the same files with the marker at the end.
func markerLast(files []string) []string {
	if i := slices.Index(files, marker); i >= 0 {
		return append(slices.Delete(files, i, i+1), marker)
	}

	return files
}

// copyAll copies the brain's files and makes its links again, and reads every
// file back. On an error it takes back what it made: a copy of somebody's
// memory that nothing knows of, and in the way of the next try.
func copyAll(from, to string, files []string, links map[string]string, rep *MoveReport, progress func(path string, done, total int)) (err error) {
	made := missingFolders(to, files, links)

	// Only what this move made: another brain may have come to the same folder
	// in the meantime.
	var written []string

	defer func() {
		if err == nil {
			return
		}

		for _, path := range written {
			_ = os.Remove(path)
		}

		// The innermost first; one that holds anything else stays.
		for _, dir := range slices.Backward(made) {
			_ = os.Remove(dir)
		}
	}()

	if err := os.MkdirAll(to, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", to, err)
	}

	for i, rel := range files {
		dst := filepath.Join(to, rel)

		made, err := copyOne(filepath.Join(from, rel), dst)
		if made {
			written = append(written, dst)
		}

		if err != nil {
			return fmt.Errorf("copying %s: %w", rel, err)
		}

		if progress != nil {
			progress(rel, i+1, len(files))
		}
	}

	for rel, target := range links {
		dst := filepath.Join(to, rel)

		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}

		if err := os.Symlink(target, dst); err != nil {
			return fmt.Errorf("making the link %s: %w", rel, err)
		}

		written = append(written, dst)
	}

	// Verify by reading both copies back. A copy that reported success and
	// wrote nothing is exactly the failure this guards against, and it is
	// silent without this step.
	for _, rel := range files {
		same, err := identical(filepath.Join(from, rel), filepath.Join(to, rel))
		if err != nil {
			return fmt.Errorf("verifying %s: %w", rel, err)
		}

		if !same {
			return fmt.Errorf("%s did not copy correctly; nothing has been deleted from %s", rel, from)
		}

		rep.Verified++
	}

	return nil
}

// missingFolders is the folders a copy will make in to, and to itself when
// it is not there, the outer ones first.
func missingFolders(to string, files []string, links map[string]string) []string {
	missing := map[string]bool{}

	for _, rel := range slices.Concat(files, slices.Collect(maps.Keys(links))) {
		for dir := filepath.Dir(rel); !missing[dir]; dir = filepath.Dir(dir) {
			if _, err := os.Lstat(filepath.Join(to, dir)); err == nil {
				break
			}

			missing[dir] = true

			if dir == "." {
				break
			}
		}
	}

	out := make([]string, 0, len(missing))
	for dir := range missing {
		out = append(out, filepath.Join(to, dir))
	}

	slices.Sort(out)

	return out
}

// landsBack is the first part of the brain in from that, copied to the folder
// to, would be written into from itself; "" for none. Every folder on the way
// is asked, not how it is written, and only what exists can be from. It is
// asked of every folder of the brain: through a mount or a junction one of
// them has another name, with nothing of the brain above it.
func landsBack(from, to string, files []string) (string, error) {
	var source []os.FileInfo

	err := filepath.WalkDir(from, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}

		info, err := os.Stat(path)
		source = append(source, info)

		return err
	})
	if err != nil {
		return "", err
	}

	asked := map[string]bool{}

	var into func(dir string) bool

	into = func(dir string) bool {
		if is, done := asked[dir]; done {
			return is
		}

		info, err := os.Stat(dir)
		is := err == nil && slices.ContainsFunc(source, func(of os.FileInfo) bool { return os.SameFile(of, info) }) ||
			filepath.Dir(dir) != dir && into(filepath.Dir(dir))
		asked[dir] = is

		if err == nil && !is {
			// Through a link: where it leads, and what that is in.
			if real, rerr := filepath.EvalSymlinks(dir); rerr == nil && real != dir {
				is = into(real)
				asked[dir] = is
			}
		}

		return is
	}

	if into(to) {
		return ".", nil
	}

	for _, rel := range files {
		if into(filepath.Dir(filepath.Join(to, rel))) {
			return rel, nil
		}
	}

	return "", nil
}

// copyMarker is copies.Marker.
const copyMarker = ".brain-copy.json"

// spaceIn is spaceOn; a test answers for it.
var spaceIn = spaceOn

// freeIn is how much room there is where a folder is or will be: asked of the
// nearest one on the way that exists.
func freeIn(dir string) (free uint64, known bool) {
	for {
		if _, err := os.Stat(dir); err == nil {
			// Some network disks answer nothing at all, which is not full.
			total, free, err := spaceIn(dir)

			return free, err == nil && total > 0
		}

		if filepath.Dir(dir) == dir {
			return 0, false
		}

		dir = filepath.Dir(dir)
	}
}

// isLink is whether something in a folder is a link, or a junction, which on
// Windows is told apart only by leading somewhere.
func isLink(path string, d os.DirEntry) bool {
	if d.Type()&os.ModeIrregular != 0 {
		_, err := os.Readlink(path)

		return err == nil
	}

	return d.Type()&os.ModeSymlink != 0
}

// linksIn is the links inside the brain, as they are written: the ones that
// lead to another place in it, which are made again where it goes, and the
// ones that lead out of it. What is behind those is not carried.
func linksIn(root string) (inside map[string]string, out []string, err error) {
	inside = map[string]string{}

	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !isLink(path, d) {
			return err
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		target, err := os.Readlink(path)
		if err != nil {
			return err
		}

		// A coding task's working copy links to its project's own packages, and
		// is made anew by the next task.
		if strings.HasPrefix(filepath.ToSlash(rel), "code/work/") {
			return nil
		}

		if !filepath.IsAbs(target) && filepath.IsLocal(filepath.Join(filepath.Dir(rel), target)) {
			inside[rel] = target
		} else {
			out = append(out, rel)
		}

		return nil
	})

	return inside, out, err
}

// inventory lists every regular file under root, relative to it.
func inventory(root string) ([]string, int64, error) {
	var files []string
	var total int64

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			return nil
		}

		// The running program's lock (server.LockName) belongs to the
		// program holding it, not to the brain: not carried along.
		if d.Name() == RunningLock {
			return nil
		}

		// Symlinks are not followed: a link pointing outside the brain would
		// drag unrelated data along, and one pointing inside would duplicate
		// it (see linksIn).
		if isLink(path, d) {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		files = append(files, rel)
		total += info.Size()

		return nil
	})

	return files, total, err
}

// copyOne copies a file to where there is none, and says whether it made one.
func copyOne(src, dst string) (made bool, err error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}

	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return false, err
	}

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, info.Mode())
	if err != nil {
		return false, err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()

		return true, err
	}

	// Sync before reporting success. Without it the bytes may still be in the
	// kernel's cache, and a verification that reads them back from cache proves
	// nothing about what reached the disk.
	if err := out.Sync(); err != nil {
		out.Close()

		return true, err
	}

	return true, out.Close()
}

// identical compares two files by size and content hash.
func identical(a, b string) (bool, error) {
	ai, err := os.Stat(a)
	if err != nil {
		return false, err
	}

	bi, err := os.Stat(b)
	if err != nil {
		return false, err
	}

	if ai.Size() != bi.Size() {
		return false, nil
	}

	ah, err := hashFile(a)
	if err != nil {
		return false, err
	}

	bh, err := hashFile(b)
	if err != nil {
		return false, err
	}

	return ah == bh, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()

	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}
