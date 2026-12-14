/*
Package carryout carries a plan of package recipes out: it makes the scratch
folder, brings the person's files in, starts the program shut in, and takes
out what it made. It is the half of using a program that touches the disk
and starts something, and it holds to what package recipes owes a person:

  - the program is started closed (package sandbox): it reads the system's
    own folders, the scratch folder and the files brought to it, writes
    only in the scratch folder, and has no network. Where this computer
    cannot do that, nothing is started;
  - a file is brought by a link in the scratch folder, under the name the
    plan chose, and is never written;
  - what the program made is copied out to a name that must be new. A name
    that was taken meanwhile is refused at the moment of taking, by the
    disk itself, and never written over;
  - what is taken is a plain file in the scratch folder, opened with no
    link followed. A link left in its place, or a folder turned into a
    link, is not followed and nothing is taken;
  - the program has as long as its recipe says. When it ends, however it
    ends, everything it started is stopped before its work is taken;
  - the result is copied, and the copy is the person's disk: a hole in
    it is copied as a hole, and a result larger than MostResult, or than
    there is room for where it goes, is not taken;
  - the scratch folder is removed whatever happened.

What the program printed comes back cut to a length and with nothing but
letters in it. It is a program's words about a file somebody else may have
made, and whoever reads it should take it as that.
*/
package carryout

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"pn-scripts-assistant/internal/brain/recipes"
	"pn-scripts-assistant/internal/brain/sandbox"
)

// MostOutput is how much of what a program printed is kept, in bytes.
const MostOutput = 6000

// MostResult is the largest file that is taken out, in bytes (64 GB):
// larger than a film a person converts, smaller than a disk.
const MostResult = 64_000_000_000

// copyPiece is how much is copied between two looks at whether to stop.
const copyPiece = 32 << 20

// Result is what carrying a plan out came to.
type Result struct {
	// Output is what the program printed, cut and cleaned.
	Output string

	// Made is the new files, as the plan named them.
	Made []string
}

/*
 * Refusal is why a plan was not carried out, or not to its end, as a key
 * a page can say in its own language and as English.
 */
type Refusal struct {
	Key  string
	Args map[string]string
	text string
}

func (r *Refusal) Error() string { return r.text }

// Keys is every key a Refusal of this package can carry.
func Keys() []string {
	return []string{"closed", "owntmp", "program", "input", "folder", "taken", "scratch", "slow", "stopped", "failed", "nothing", "large"}
}

func refuse(key string, args map[string]string, format string, a ...any) *Refusal {
	if args == nil {
		args = map[string]string{}
	}

	return &Refusal{Key: key, Args: args, text: fmt.Sprintf(format, a...)}
}

// The ways the machine is asked; tests replace them.
var (
	canClose  = sandbox.CanClose
	canOwnTmp = sandbox.CanOwnTmp

	// beforeTaking runs between the program ending and its work being
	// taken out.
	beforeTaking = func() {}

	mostResult = int64(MostResult)

	// roomAt is how many bytes a folder's disk has free for this person.
	roomAt = room
)

/*
 * Ready is why this computer cannot carry such a plan out at all, or nil.
 * Asked before a person is asked anything, so that a yes is never given
 * to what could only fail.
 */
func Ready(plan recipes.Plan) error {
	if !canClose() {
		return refuse("closed", nil, "this computer cannot keep a program away from your files and the network, so no program is used this way here")
	}

	for _, need := range plan.Needs {
		if need == recipes.OwnTmp && !canOwnTmp() {
			return refuse("owntmp", nil, "this program needs a temporary folder of its own, and this system does not let an ordinary program have one")
		}
	}

	return nil
}

/*
 * Check is what can be seen on the disk before anything starts: every
 * file to read is there and is a file, every new name is free and its
 * folder is there. Out sees to the same again when it brings and takes.
 */
func Check(plan recipes.Plan) error {
	for _, b := range plan.Brings {
		if _, err := realFile(b.From); err != nil {
			return err
		}
	}

	for _, t := range plan.Takes {
		if err := free(t.To); err != nil {
			return err
		}
	}

	return nil
}

// realFile is where a file to read really is, links followed, and that it
// is a plain file.
func realFile(place string) (string, error) {
	real, err := filepath.EvalSymlinks(place)
	if err != nil {
		return "", refuse("input", map[string]string{"place": place}, "there is no file at %q", place)
	}

	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return "", refuse("input", map[string]string{"place": place}, "%q is not a file", place)
	}

	return real, nil
}

// free is that nothing has the name yet and the folder for it is there.
func free(place string) error {
	if info, err := os.Stat(filepath.Dir(place)); err != nil || !info.IsDir() {
		return refuse("folder", map[string]string{"place": place}, "the folder for %q is not there", place)
	}

	if _, err := os.Lstat(place); err == nil {
		return refuse("taken", map[string]string{"place": place}, "there is already something at %q, and nothing is written over", place)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return refuse("folder", map[string]string{"place": place}, "%q cannot be looked at", place)
	}

	return nil
}

// plain is the letters a scratch folder is named in (as recipes asks).
var plain = regexp.MustCompile(`^[A-Za-z0-9._~/\\:-]+$`)

// kept is how long a scratch folder nobody removed is left before the
// next use clears it away: far longer than any recipe may run.
const kept = 6 * time.Hour

/*
 * NewScratch is a name for a scratch folder nobody has, in a folder only
 * this person reads. The folder itself is made by Out. Whatever an
 * earlier run that was cut short left there is cleared away first.
 */
func NewScratch() (string, error) {
	base := ""

	if cache, err := account.CacheDir(); err == nil && plain.MatchString(cache) {
		base = filepath.Join(cache, "pn-scripts-assistant", "use")
	} else {
		// A home written in other letters: the temporary folder, in a
		// folder of this person's own.
		base = filepath.Join(os.TempDir(), "pn-scripts-assistant-use-"+strconv.Itoa(os.Getuid()))
	}

	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", refuse("scratch", nil, "no scratch folder could be made: %v", err)
	}

	info, err := os.Lstat(base)
	if err != nil || !info.IsDir() || !mine(info) {
		return "", refuse("scratch", nil, "the scratch folder %q is not this person's own", base)
	}

	real, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", refuse("scratch", nil, "no scratch folder could be made: %v", err)
	}

	sweep(real)

	var b [8]byte

	if _, err := rand.Read(b[:]); err != nil {
		return "", refuse("scratch", nil, "no scratch folder could be named: %v", err)
	}

	return filepath.Join(real, "u"+hex.EncodeToString(b[:])), nil
}

// sweep removes the scratch folders an earlier run left long ago.
func sweep(base string) {
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}

	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !e.IsDir() || !strings.HasPrefix(e.Name(), "u") || time.Since(info.ModTime()) < kept {
			continue
		}

		remove(filepath.Join(base, e.Name()))
	}
}

// remove takes a scratch folder away, also when a program left folders
// in it that it made unwritable.
func remove(dir string) {
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			os.Chmod(path, 0o700)
		}

		return nil
	})

	os.RemoveAll(dir)
}

// The folders every program is given in its scratch folder. A recipe's
// own folders begin with a letter, so these never meet them.
const (
	homeDir = "_home"
	tmpDir  = "_tmp"
)

/*
 * Out carries plan out with the program at program, a whole path. The
 * scratch folder is the one the plan was made with, and must not exist.
 */
func Out(ctx context.Context, plan recipes.Plan, program string, scratch string) (Result, error) {
	if err := Ready(plan); err != nil {
		return Result{}, err
	}

	real, err := filepath.EvalSymlinks(program)
	if err != nil || !filepath.IsAbs(program) {
		return Result{}, refuse("program", nil, "the program is not at %q", program)
	}

	if info, err := os.Stat(real); err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
		return Result{}, refuse("program", nil, "%q is not a program", program)
	}

	if err := inside(plan, scratch); err != nil {
		return Result{}, err
	}

	if err := Check(plan); err != nil {
		return Result{}, err
	}

	if err := os.Mkdir(scratch, 0o700); err != nil {
		return Result{}, refuse("scratch", nil, "the scratch folder could not be made: %v", err)
	}

	defer remove(scratch)

	home, tmp := filepath.Join(scratch, homeDir), filepath.Join(scratch, tmpDir)

	for _, dir := range append([]string{home, tmp}, plan.Folders...) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Result{}, refuse("scratch", nil, "the scratch folder could not be made: %v", err)
		}
	}

	readable := append(sandbox.System(), real)

	for _, b := range plan.Brings {
		from, err := realFile(b.From)
		if err != nil {
			return Result{}, err
		}

		if err := os.Symlink(from, b.As); err != nil {
			return Result{}, refuse("scratch", nil, "%q could not be brought: %v", b.From, err)
		}

		readable = append(readable, from)
	}

	spec := sandbox.Spec{
		Dir: scratch, Closed: true, Writable: []string{scratch}, Readable: readable,
		Env: append([]string{
			"HOME=" + home, "TMPDIR=" + tmp, "TMP=" + tmp, "TEMP=" + tmp,
			"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
			"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
			"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
			"XDG_RUNTIME_DIR=" + tmp,
			"GOPATH=", "GOCACHE=", "GOMODCACHE=",
		}, plan.Env...),
	}

	for _, need := range plan.Needs {
		if need == recipes.OwnTmp {
			spec.OwnTmp = tmp
		}
	}

	seconds := plan.Seconds
	if seconds <= 0 {
		seconds = 60
	}

	timed, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()

	cmd, err := sandbox.Command(timed, spec, append([]string{real}, plan.Args...)...)
	if err != nil {
		if errors.Is(err, sandbox.ErrNoOwnTmp) {
			return Result{}, refuse("owntmp", nil, "this program needs a temporary folder of its own, and this system does not let an ordinary program have one")
		}

		if errors.Is(err, sandbox.ErrNotClosed) {
			return Result{}, refuse("closed", nil, "this computer cannot keep a program away from your files and the network, so no program is used this way here")
		}

		return Result{}, refuse("program", nil, "the program could not be started: %v", err)
	}

	out := &bounded{most: MostOutput}

	cmd.Stdin = nil
	cmd.Stdout, cmd.Stderr = out, out

	// Whatever the program started ends with it, also when the program
	// itself ended well (ended).
	err = ended(cmd)

	said := out.String()

	switch {
	case ctx.Err() != nil:
		return Result{Output: said}, refuse("stopped", nil, "the program was stopped before it was done")
	case timed.Err() != nil:
		return Result{Output: said}, refuse("slow", map[string]string{"seconds": strconv.Itoa(seconds)},
			"the program was still working after %d seconds and was stopped", seconds)
	}

	// A helper that held the program's output open after it ended: the
	// program has ended, and how it ended is what counts.
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil {
		err = nil

		if code := cmd.ProcessState.ExitCode(); code != 0 {
			return Result{Output: said}, refuse("failed", map[string]string{"code": strconv.Itoa(code)},
				"the program ended with an error (code %d)", code)
		}
	}

	var exit *exec.ExitError

	if errors.As(err, &exit) {
		return Result{Output: said}, refuse("failed", map[string]string{"code": strconv.Itoa(exit.ExitCode())},
			"the program ended with an error (code %d)", exit.ExitCode())
	}

	if err != nil {
		return Result{Output: said}, refuse("program", nil, "the program could not be started: %v", err)
	}

	beforeTaking()

	res := Result{Output: said}

	for _, t := range plan.Takes {
		if err := take(ctx, scratch, t); err != nil {
			// Half a result is none: what was already taken goes back.
			for _, made := range res.Made {
				os.Remove(made)
			}

			res.Made = nil

			return res, err
		}

		res.Made = append(res.Made, t.To)
	}

	return res, nil
}

// inside holds a plan made by hand to the same promise as one made by
// recipes: everything it names in the scratch folder is in this one.
func inside(plan recipes.Plan, scratch string) error {
	bad := refuse("scratch", nil, "the plan was not made for this scratch folder")

	if !filepath.IsAbs(scratch) || filepath.Clean(scratch) != scratch || scratch == filepath.Dir(scratch) {
		return bad
	}

	within := func(path string) bool {
		rel, err := filepath.Rel(scratch, path)

		return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) &&
			filepath.Clean(path) == path
	}

	for _, f := range plan.Folders {
		if !within(f) {
			return bad
		}
	}

	for _, b := range plan.Brings {
		if !within(b.As) || filepath.Dir(b.As) != scratch {
			return bad
		}
	}

	for _, t := range plan.Takes {
		if !within(t.Made) {
			return bad
		}
	}

	return nil
}

/*
 * take gives the person the file the program made, under a new name.
 *
 * It is opened once, from the scratch folder down with no link followed
 * on the way (openMade), looked at through that opening, and copied from
 * it into a file that must be new. So what arrives is what was a plain
 * file in the scratch folder at that moment: not a link put in its place,
 * not a file of the person's reached through a folder turned into a link,
 * and not one file with anything a program still holds open.
 */
func take(ctx context.Context, scratch string, t recipes.Take) error {
	nothing := refuse("nothing", map[string]string{"place": t.To}, "the program made nothing to save as %q", t.To)

	src, err := openMade(scratch, t.Made)
	if err != nil {
		return nothing
	}

	defer src.Close()

	info, err := src.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nothing
	}

	// It is copied, so its size is the person's to pay for: no larger
	// than any result may be, nor than there is room for where it goes.
	if info.Size() > mostResult || info.Size() > roomAt(filepath.Dir(t.To)) {
		return refuse("large", map[string]string{"place": t.To}, "what the program made is too large to save as %q", t.To)
	}

	dst, err := os.OpenFile(t.To, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return refuse("taken", map[string]string{"place": t.To}, "there is already something at %q, and nothing is written over", t.To)
		}

		return refuse("folder", map[string]string{"place": t.To}, "%q could not be written: %v", t.To, err)
	}

	err = copyOut(ctx, dst, src, info.Size())

	if err == nil {
		err = dst.Sync()
	}

	if cerr := dst.Close(); err == nil {
		err = cerr
	}

	if err != nil {
		os.Remove(t.To)

		if ctx.Err() != nil {
			return refuse("stopped", nil, "the program was stopped before it was done")
		}

		return refuse("folder", map[string]string{"place": t.To}, "%q could not be written: %v", t.To, err)
	}

	return nil
}

/*
 * copyOut copies size bytes of src into dst: what was written as what was
 * written, a hole as a hole (dataFrom tells them apart where the disk
 * can), a piece at a time so that it can be stopped, and never more than
 * the size that was looked at, whatever the file has grown to since.
 */
func copyOut(ctx context.Context, dst, src *os.File, size int64) error {
	at := int64(0)

	for at < size {
		data, hole := dataFrom(src, at, size)
		if data >= size {
			break
		}

		if _, err := src.Seek(data, io.SeekStart); err != nil {
			return err
		}

		if _, err := dst.Seek(data, io.SeekStart); err != nil {
			return err
		}

		for left := hole - data; left > 0; {
			if err := ctx.Err(); err != nil {
				return err
			}

			n, err := io.CopyN(dst, src, min(left, copyPiece))
			left -= n

			if err == io.EOF {
				// Shorter than it was a moment ago: what is there is taken.
				return dst.Truncate(size)
			}

			if err != nil {
				return err
			}
		}

		at = hole
	}

	// A hole at the end is made by saying how long the file is.
	return dst.Truncate(size)
}

// bounded keeps the first bytes written to it and counts the rest.
type bounded struct {
	most int
	buf  bytes.Buffer
	more int
}

func (b *bounded) Write(p []byte) (int, error) {
	room := b.most - b.buf.Len()
	if room > len(p) {
		room = len(p)
	}

	if room > 0 {
		b.buf.Write(p[:room])
	}

	b.more += len(p) - max(room, 0)

	return len(p), nil
}

/*
 * String is what was kept, as text a person and a model can be shown:
 * whole letters only, no control characters but the line break and the
 * tab, none of the characters that turn the order of a line around.
 */
func (b *bounded) String() string {
	var out strings.Builder

	data := b.buf.Bytes()

	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		data = data[size:]

		switch {
		case r == utf8.RuneError && size <= 1:
			continue
		case r == '\n' || r == '\t':
			out.WriteRune(r)
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Co, r):
			continue
		default:
			out.WriteRune(r)
		}
	}

	text := strings.TrimSpace(out.String())

	if b.more > 0 {
		text += fmt.Sprintf("\n(%d more bytes were not kept)", b.more)
	}

	return text
}
