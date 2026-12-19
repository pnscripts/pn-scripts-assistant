package office

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"pn-scripts-assistant/internal/account"
)

/*
 * The office folder. Everything an office shares is a file in it:
 *
 *	office.json                           the manifest
 *	joins/<seat>.json                     requests to join
 *	library/entries/<id>.json             what is in the shared library
 *	library/files/<sha256>/<name>         the files themselves
 *	audit/<seat>.jsonl                    each seat's audit log
 *	approvals/requests/<id>.json          requests for an approval
 *	approvals/decisions/<id>.<seat>.json  the decisions
 *
 * The folder is written by every seat and, on a share, by anybody else who
 * can reach it. So this file trusts nothing it finds there:
 *
 *   - A name is only ever a plain file name made here from an id. Nothing
 *     read from the folder is used as a path.
 *   - Nothing is read or written through a link. A link in the office
 *     folder that points at somebody's documents would otherwise turn
 *     "write the manifest" into "write over that file": every part of a
 *     path below the folder is looked at with Lstat, and a link is refused.
 *     (The folder itself may be reached through a link: that one the person
 *     chose.)
 *   - A file is read up to a limit set by what it is, and refused whole
 *     when it is larger. A manifest of 100 MB is not a manifest.
 *   - A file is written whole or not at all: to a temporary file beside
 *     it, then renamed over it. Somebody else's program reading the folder
 *     while this one writes finds the old file or the new one.
 *
 * Files are 0644 and folders 0755: nothing in the folder is personal, and
 * every seat must be able to read all of it.
 */

// The names in the folder.
const (
	ManifestFile = "office.json"

	joinsDir     = "joins"
	entriesDir   = "library/entries"
	filesDir     = "library/files"
	auditDir     = "audit"
	requestsDir  = "approvals/requests"
	decisionsDir = "approvals/decisions"
)

// The folders of the office folder, as paths with forward slashes.
const (
	JoinsDir     = joinsDir
	EntriesDir   = entriesDir
	FilesDir     = filesDir
	AuditDir     = auditDir
	RequestsDir  = requestsDir
	DecisionsDir = decisionsDir
)

// The most each kind of file may be.
const (
	MaxManifest = 1 << 20 // a licence, five thousand seats at most, the rules
	MaxSmall    = 64 << 10
	MaxListed   = 20000 // names read from one folder
)

var shaForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

// JoinFile is where a seat's request to join is.
func JoinFile(seat string) (string, error) { return idFile(joinsDir, seat, ".json") }

// EntryFile is where a library entry is.
func EntryFile(id string) (string, error) { return idFile(entriesDir, id, ".json") }

// AuditFile is where a seat's audit log is.
func AuditFile(seat string) (string, error) { return idFile(auditDir, seat, ".jsonl") }

// RequestFile is where a request for an approval is.
func RequestFile(id string) (string, error) { return idFile(requestsDir, id, ".json") }

// DecisionFile is where a seat's decision on a request is.
func DecisionFile(request, seat string) (string, error) {
	if !ValidID(request) || !ValidID(seat) {
		return "", refuse(FileName, "not the id of a request and of a seat")
	}

	return decisionsDir + "/" + request + "." + seat + ".json", nil
}

// LibraryFile is where a file of the shared library is: by the hash of
// what is in it, then by its name.
func LibraryFile(sha256hex, name string) (string, error) {
	if !shaForm.MatchString(sha256hex) || !ValidFileName(name) {
		return "", refuse(FileName, "not a hash and a plain file name")
	}

	return filesDir + "/" + sha256hex + "/" + name, nil
}

func idFile(dir, id, ext string) (string, error) {
	if !ValidID(id) {
		return "", refuse(FileName, "%q is not an id", id)
	}

	return dir + "/" + id + ext, nil
}

// IDOfFile is the id a file in one of the folders above is named for:
// "s1.json" with ".json" gives "s1". Not ok for any other name.
func IDOfFile(name, ext string) (string, bool) {
	id, found := strings.CutSuffix(name, ext)

	return id, found && ValidID(id)
}

/*
 * ValidFileName reports whether name is a plain file name that means the
 * same on every system an office runs on: no path parts, nothing a file
 * system reads as special, no name Windows keeps for a device, and nothing
 * hidden.
 */
func ValidFileName(name string) bool {
	if name == "" || len(name) > 120 || !utf8.ValidString(name) || name[0] == '.' || deviceName(name) {
		return false
	}

	if last := name[len(name)-1]; last == '.' || last == ' ' {
		return false
	}

	for _, r := range name {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) || r == 0x2028 || r == 0x2029 || r == utf8.RuneError {
			return false
		}
	}

	return name == strings.TrimSpace(name)
}

/*
 * inside is the path of rel (forward slashes, every part a plain name)
 * under folder, after looking at every part that exists: a link anywhere
 * below the folder is refused, and so is a file where a folder belongs.
 */
func inside(folder, rel string) (string, error) {
	if folder == "" {
		return "", errors.New("office: no folder")
	}

	at := filepath.Clean(folder)
	parts := strings.Split(rel, "/")

	for i, part := range parts {
		if !ValidFileName(part) {
			return "", refuse(FileName, "%q is not a plain name", part)
		}

		at = filepath.Join(at, part)

		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err != nil {
			return "", err
		}

		if info.Mode()&os.ModeSymlink != 0 {
			return "", refuse(FileLink, "%s in the office folder is a link", strings.Join(parts[:i+1], "/"))
		}

		if i < len(parts)-1 && !info.IsDir() {
			return "", refuse(FileLink, "%s in the office folder is not a folder", strings.Join(parts[:i+1], "/"))
		}

		if i == len(parts)-1 && info.IsDir() {
			return "", refuse(FileLink, "%s in the office folder is a folder", rel)
		}
	}

	return at, nil
}

// folderOf makes the folders rel lies in, and gives rel's path.
func folderOf(folder, rel string) (string, error) {
	path, err := inside(folder, rel)
	if err != nil {
		return "", err
	}

	account.Guard(path)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}

	// Looked at again now that the folders exist: one of them may have
	// been made, as a link, between the look and the making.
	return inside(folder, rel)
}

/*
 * openRead opens a file for reading without following a link in its last
 * part (finding 19 of the review of 2.0.0). Every part of a path is looked
 * at with Lstat first (inside), and a link put in the file's place between
 * that look and the open would otherwise be followed. On Unix the open
 * itself refuses it (O_NOFOLLOW); Windows has no such flag here and keeps
 * to the look.
 */
func openRead(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|noFollow, 0)
}

// notALink says an open that met a link as the refusal a link is.
func notALink(rel string, err error) error {
	if isLinkError(err) {
		return refuse(FileLink, "%s in the office folder is a link", rel)
	}

	return err
}

// Piece is how much of a large file is read or written at a time.
const Piece = 256 << 10

/*
 * WriteStream writes rel in the office folder from src, a piece at a
 * time, whole or not at all: to a temporary file beside it, renamed over
 * it only when src ended and check (when not nil) agrees with what was
 * written. tick, when not nil, is told after every piece how many bytes
 * it was, so whoever waits knows the file still comes.
 */
func WriteStream(folder, rel string, src io.Reader, tick func(n int64), check func(written int64) error) error {
	account.Guard(folder)

	if info, err := os.Stat(folder); err != nil {
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("office: %s is not a folder", folder)
	}

	path, err := folderOf(folder, rel)
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}

	name := tmp.Name()

	fail := func(err error) error {
		tmp.Close()
		os.Remove(name)

		return err
	}

	var (
		written int64
		buf     = make([]byte, Piece)
	)

	for {
		n, rerr := io.ReadFull(src, buf)

		if n > 0 {
			if _, err := tmp.Write(buf[:n]); err != nil {
				return fail(err)
			}

			written += int64(n)

			if tick != nil {
				tick(int64(n))
			}
		}

		if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
			break
		}

		if rerr != nil {
			return fail(rerr)
		}
	}

	if check != nil {
		if err := check(written); err != nil {
			return fail(err)
		}
	}

	if err := tmp.Chmod(0o644); err != nil && runtime.GOOS != "windows" {
		return fail(err)
	}

	if err := tmp.Sync(); err != nil {
		return fail(fmt.Errorf("flushing %s: %w", rel, err))
	}

	if err := tmp.Close(); err != nil {
		os.Remove(name)

		return err
	}

	if err := os.Rename(name, path); err != nil {
		os.Remove(name)

		return err
	}

	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}

	return nil
}

/*
 * OpenFile opens rel in the office folder for reading, when it is a plain
 * file of at most max bytes: for a file too large to hold whole. The
 * caller closes it, and reads no more than max of it.
 */
func OpenFile(folder, rel string, max int64) (*os.File, int64, error) {
	path, err := inside(folder, rel)
	if err != nil {
		return nil, 0, err
	}

	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}

	if !info.Mode().IsRegular() {
		return nil, 0, refuse(FileLink, "%s in the office folder is not a file", rel)
	}

	if info.Size() > max {
		return nil, 0, refuse(FileTooBig, "%s is %d bytes, more than the %d it may be", rel, info.Size(), max)
	}

	f, err := openRead(path)
	if err != nil {
		return nil, 0, notALink(rel, err)
	}

	return f, info.Size(), nil
}

/*
 * WriteFile writes rel in the office folder, whole or not at all. The
 * folders it lies in are made when they are not there; the office folder
 * itself is not (a folder that is away is away, not to be made anew
 * somewhere it was never chosen).
 */
func WriteFile(folder, rel string, data []byte) error {
	account.Guard(folder)

	if info, err := os.Stat(folder); err != nil {
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("office: %s is not a folder", folder)
	}

	path, err := folderOf(folder, rel)
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}

	name := tmp.Name()

	fail := func(err error) error {
		tmp.Close()
		os.Remove(name)

		return err
	}

	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}

	if err := tmp.Chmod(0o644); err != nil && runtime.GOOS != "windows" {
		return fail(err)
	}

	if err := tmp.Sync(); err != nil {
		return fail(fmt.Errorf("flushing %s: %w", rel, err))
	}

	if err := tmp.Close(); err != nil {
		os.Remove(name)

		return err
	}

	if err := os.Rename(name, path); err != nil {
		os.Remove(name)

		return err
	}

	// The folder's own record of the name. Not every share can do this,
	// and the file is whole either way.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}

	return nil
}

/*
 * AppendFile adds data to the end of rel in one write. For the audit log,
 * the one file of an office that grows: only the seat it belongs to writes
 * it.
 */
func AppendFile(folder, rel string, data []byte) error {
	account.Guard(folder)

	if _, err := os.Stat(folder); err != nil {
		return err
	}

	path, err := folderOf(folder, rel)
	if err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND|noFollow, 0o644)
	if err != nil {
		return notALink(rel, err)
	}

	if _, err := f.Write(data); err != nil {
		f.Close()

		return err
	}

	if err := f.Sync(); err != nil {
		f.Close()

		return fmt.Errorf("flushing %s: %w", rel, err)
	}

	return f.Close()
}

/*
 * ReadFile reads rel in the office folder when it is a plain file of at
 * most max bytes. A larger one is refused before a byte of it is read
 * (FileTooBig); a link, or anything that is not a file, is refused
 * (FileLink). A file that is not there is fs.ErrNotExist.
 */
func ReadFile(folder, rel string, max int64) ([]byte, error) {
	path, err := inside(folder, rel)
	if err != nil {
		return nil, err
	}

	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() {
		return nil, refuse(FileLink, "%s in the office folder is not a file", rel)
	}

	if info.Size() > max {
		return nil, refuse(FileTooBig, "%s is %d bytes, more than the %d it may be", rel, info.Size(), max)
	}

	f, err := openRead(path)
	if err != nil {
		return nil, notALink(rel, err)
	}
	defer f.Close()

	// The size was a moment ago: the limit is held while reading too.
	raw, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}

	if int64(len(raw)) > max {
		return nil, refuse(FileTooBig, "%s is more than the %d bytes it may be", rel, max)
	}

	return raw, nil
}

// RemoveFile removes rel from the office folder. A link is removed as the
// link it is, never what it points at; a file that is not there is no
// error.
func RemoveFile(folder, rel string) error {
	account.Guard(folder)

	parts := strings.Split(rel, "/")

	// Every folder on the way is looked at; the last part may be anything
	// but a folder.
	if len(parts) > 1 {
		if _, err := inside(folder, strings.Join(parts[:len(parts)-1], "/")+"/x"); err != nil {
			return err
		}
	}

	if !ValidFileName(parts[len(parts)-1]) {
		return refuse(FileName, "%q is not a plain name", parts[len(parts)-1])
	}

	path := filepath.Join(filepath.Clean(folder), filepath.FromSlash(rel))

	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	if info.IsDir() {
		return refuse(FileLink, "%s in the office folder is a folder", rel)
	}

	return os.Remove(path)
}

/*
 * List is the names of the plain files in the folder rel of the office
 * folder, sorted, at most MaxListed of them. Links, folders and hidden
 * names (the temporary files of a write in progress) are not listed. A
 * folder that is not there yet lists nothing.
 */
func List(folder, rel string) ([]string, error) {
	dir, err := inside(folder, rel+"/x")
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(filepath.Dir(dir))
	if errors.Is(err, fs.ErrNotExist) {
		if _, gone := os.Stat(folder); gone != nil {
			return nil, gone
		}

		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var names []string

	for _, e := range entries {
		if !e.Type().IsRegular() || !ValidFileName(e.Name()) {
			continue
		}

		names = append(names, e.Name())
	}

	sort.Strings(names)

	if len(names) > MaxListed {
		names = names[:MaxListed]
	}

	return names, nil
}

// ReadManifest reads office.json. Whether to believe it is Believe's to
// say. A folder with no office.json is fs.ErrNotExist.
func ReadManifest(folder string) (Manifest, error) {
	raw, err := ReadFile(folder, ManifestFile, MaxManifest)
	if err != nil {
		return Manifest{}, err
	}

	return Decode(raw)
}

// WriteManifest writes office.json. Only a sealed manifest is written.
func WriteManifest(folder string, m Manifest) error {
	if !Signed(m, m.AdminKey) {
		return refuse(HeldSignature, "a manifest is written signed")
	}

	raw, err := Encode(m)
	if err != nil {
		return err
	}

	return WriteFile(folder, ManifestFile, raw)
}

// WriteJoin writes a seat's request to join into the folder.
func WriteJoin(folder string, j Join) error {
	if err := j.Verify(); err != nil {
		return err
	}

	rel, err := JoinFile(j.Seat)
	if err != nil {
		return err
	}

	raw, err := marshalLine(j)
	if err != nil {
		return err
	}

	return WriteFile(folder, rel, raw)
}

// RefusedFile is a file in the office folder that was not believed.
type RefusedFile struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

/*
 * ReadJoins is every request to join waiting in the folder, oldest first,
 * and the files there that are not one. A request counts only when the
 * file is named for the seat it is about: a file s1.json that asks for
 * seat s2 is somebody trying to have one request accepted as another.
 */
func ReadJoins(folder string) (joins []Join, refused []RefusedFile, err error) {
	names, err := List(folder, joinsDir)
	if err != nil {
		return nil, nil, err
	}

	for _, name := range names {
		seat, ok := IDOfFile(name, ".json")
		if !ok {
			refused = append(refused, RefusedFile{Name: name, Why: FileName})

			continue
		}

		raw, err := ReadFile(folder, joinsDir+"/"+name, MaxSmall)
		if err != nil {
			refused = append(refused, RefusedFile{Name: name, Why: orBad(err, BadJoin)})

			continue
		}

		var j Join
		if err := strict(raw, &j); err != nil || j.Verify() != nil {
			refused = append(refused, RefusedFile{Name: name, Why: BadJoin})

			continue
		}

		if j.Seat != seat {
			refused = append(refused, RefusedFile{Name: name, Why: JoinName})

			continue
		}

		joins = append(joins, j)
	}

	sort.SliceStable(joins, func(a, b int) bool {
		if !joins[a].Asked.Equal(joins[b].Asked) {
			return joins[a].Asked.Before(joins[b].Asked)
		}

		return joins[a].Seat < joins[b].Seat
	})

	return joins, refused, nil
}

// RemoveJoin takes a request to join out of the folder: accepted, or
// turned down.
func RemoveJoin(folder, seat string) error {
	rel, err := JoinFile(seat)
	if err != nil {
		return err
	}

	return RemoveFile(folder, rel)
}

func orBad(err error, bad string) string {
	if why := Why(err); why != "" {
		return why
	}

	return bad
}

// Strict reads exactly one JSON value with no unknown field from raw into
// v: how every record of an office is read.
func Strict(raw []byte, v any) error { return strict(raw, v) }

/*
 * ReadTail reads the last bytes of rel, at most max of them, and says how
 * large the whole file is. For the audit log, whose end is all that is
 * needed to add to it. A file that is not there is fs.ErrNotExist.
 */
func ReadTail(folder, rel string, max int64) (tail []byte, size int64, err error) {
	path, err := inside(folder, rel)
	if err != nil {
		return nil, 0, err
	}

	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}

	if !info.Mode().IsRegular() {
		return nil, 0, refuse(FileLink, "%s in the office folder is not a file", rel)
	}

	f, err := openRead(path)
	if err != nil {
		return nil, 0, notALink(rel, err)
	}
	defer f.Close()

	size = info.Size()

	from := size - max
	if from < 0 {
		from = 0
	}

	tail = make([]byte, size-from)

	n, err := f.ReadAt(tail, from)
	if err != nil && !(errors.Is(err, io.EOF) && int64(n) == size-from) {
		return nil, 0, err
	}

	return tail, size, nil
}

// TruncateFile cuts rel to size bytes. For the audit log only: taking a
// line that was torn by a crash off its end.
func TruncateFile(folder, rel string, size int64) error {
	account.Guard(folder)

	path, err := inside(folder, rel)
	if err != nil {
		return err
	}

	info, err := os.Lstat(path)
	if err != nil {
		return err
	}

	if !info.Mode().IsRegular() || size < 0 || size > info.Size() {
		return refuse(FileLink, "%s in the office folder cannot be cut to %d bytes", rel, size)
	}

	f, err := os.OpenFile(path, os.O_WRONLY|noFollow, 0)
	if err != nil {
		return notALink(rel, err)
	}

	if err := f.Truncate(size); err != nil {
		f.Close()

		return err
	}

	return f.Close()
}

// Reachable is nil when the office folder is there now: a share that is
// connected, a drive that is plugged in.
func Reachable(folder string) error {
	info, err := os.Stat(folder)
	if err != nil {
		return err
	}

	if !info.IsDir() {
		return fmt.Errorf("office: %s is not a folder", folder)
	}

	return nil
}
