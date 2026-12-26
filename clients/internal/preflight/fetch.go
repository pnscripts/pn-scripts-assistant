package preflight

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"strings"
	"sync/atomic"
	"time"

	"github.com/klauspost/compress/zstd"
)

/*
 * Installing the things that have no package.
 *
 * Ollama, piper and whisper.cpp are all distributed as an archive from their
 * own project, and the usual instruction for each is to pipe a remote script
 * into a shell. This does not do that, and will not: a script fetched and run
 * unread can do anything at all, and an application that teaches its owner to
 * accept that has taught them something worse than it fixed.
 *
 * What happens instead is narrow and inspectable. A file is downloaded over
 * HTTPS from the project's own release host, its size is checked, and the
 * archive is unpacked into the user's own directory. Nothing downloaded is
 * executed during installation, nothing needs a password, and nothing outside
 * the home directory is touched.
 */

// allowedHosts are the projects whose own releases may be fetched.
//
// A list, so that a redirect to somewhere else fails rather than being
// followed. Everything here is the upstream project for a thing the owner has
// asked to install.
var allowedHosts = map[string]bool{
	"ollama.com":     true,
	"nodejs.org":     true,
	"github.com":     true,
	"huggingface.co": true,

	// The job classifications' own servers. See install_catalogues.go.
	"ec.europa.eu":       true,
	"www.onetcenter.org": true,
}

/*
 * allowedSuffixes are the content hosts those projects redirect to.
 *
 * A release download from github.com does not come from github.com: it answers
 * with a redirect to a signed URL on release-assets.githubusercontent.com, and
 * which subdomain that is has changed at least twice. Matching the parent
 * domain is safe in a way that matching a substring would not be — nobody else
 * can be given a name under githubusercontent.com — and it is checked with a
 * leading dot so that a host merely ending in those letters does not qualify.
 *
 * Found by running the installer rather than by reading it: the first attempt
 * refused its own download halfway through.
 */
var allowedSuffixes = []string{
	".githubusercontent.com",
	".huggingface.co",
	".hf.co",
}

/*
 * mostBytes bounds a download that has no size written down, so a wrong URL
 * or a server that never stops sending cannot fill the disk.
 *
 * It was 64GB, sized for language models when they were going to be fetched
 * through here (ADR 0008). They never were: Ollama fetches its own. What does
 * come through here is Ollama itself (about 1.3GB), the job catalogues (tens
 * of megabytes each) and the pinned parts, which carry their own exact size.
 * Four gigabytes is three times the largest of those and still a bound.
 */
const mostBytes = 4 << 30

// expect is what a download must turn out to be before it is given its name.
// The zero value is a download with no checksum written down, bounded by
// mostBytes; a pinned file names its digest and its exact size.
type expect struct {
	algorithm string
	sum       string
	most      int64
}

func (e expect) limit() int64 {
	if e.most > 0 {
		return e.most
	}

	return mostBytes
}

/*
 * download fetches one file, reporting progress as it goes.
 *
 * The progress matters more than it looks. These are hundreds of megabytes on
 * a home connection, and a button that does nothing visible for four minutes
 * is a button somebody presses again.
 */
func download(from, to string, w io.Writer) error {
	return downloadExpecting(from, to, expect{}, w)
}

// downloadExpecting is download for a file whose digest and size are known:
// it is given its name only if it is exactly that file.
func downloadExpecting(from, to string, want expect, w io.Writer) error {
	// Where it is allowed to fetch from, decided before anything is opened.
	// downloadVia does the work and does not repeat this check, which is why
	// nothing outside this file may call it with an address from elsewhere.
	if err := allowed(from); err != nil {
		return err
	}

	client := &http.Client{
		Timeout: 2 * time.Hour,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// Redirects are normal here — release hosts hand off to a CDN —
			// but each hop is checked rather than trusted because the first
			// one was.
			return allowed(req.URL.String())
		},
	}

	return downloadVia(client, from, to, want, w)
}

/*
 * downloadVia is the fetching, separated from the deciding.
 *
 * Split out so the part that has been wrong — what is left on disk when a
 * download stops early — can be tested against a server that stops early. It
 * carries no opinion about which addresses are allowed; download does that
 * above, before this is reached.
 */
func downloadVia(client *http.Client, from, to string, want expect, w io.Writer) error {
	// The digest is decided to be checkable before a byte is fetched, so a
	// misspelt algorithm cannot turn into an unchecked install.
	sum, err := hasher(want.algorithm)
	if err != nil {
		return err
	}

	most := want.limit()

	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Also while nothing arrives: a connection that hangs is ended as well.
	go endWhenAsked(ctx, cancel, w)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return err
	}

	res, err := client.Do(req)
	if ctx.Err() != nil {
		return ErrPaused
	}

	if err != nil {
		return fmt.Errorf("fetching %s: %w", from, err)
	}

	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", from, res.Status)
	}

	// Said up front by the server: refused before anything is written.
	if res.ContentLength > most {
		return fmt.Errorf("%s is %s, more than the %s it may be; nothing was downloaded",
			filepath.Base(from), readable(res.ContentLength), readable(most))
	}

	/*
	 * Written beside the destination and moved into place at the end.
	 *
	 * It used to write straight to the final path, which turns "somebody
	 * closed the window" into a permanent broken install: a 488MB speech model
	 * interrupted at 60MB leaves a 60MB file with the right name, and every
	 * check in this program that asks "is it installed" looks at the name and
	 * the size and says yes. Whisper then fails to load it, with an error
	 * about the file format, on a machine where nothing appears to be wrong.
	 *
	 * A part file is nothing anybody mistakes for the real thing, and it is
	 * removed on the way out however this ends. The rename is the only moment
	 * the install becomes true, and a rename is atomic.
	 */
	// Ending in .part and starting with the destination's own name, which is
	// what ClearHalfFinished looks for after an interruption.
	file, err := os.CreateTemp(filepath.Dir(to), filepath.Base(to)+".*.part")
	if err != nil {
		return err
	}

	// Its own name, so two downloads of one file never write into each other.
	part := file.Name()

	// Removed unless the rename below has already taken it. Interruptions get
	// here through the process dying rather than through this defer, which is
	// why the name matters as much as the cleanup.
	defer func() {
		file.Close()
		os.Remove(part)
	}()

	// Unescaped, so a file name with spaces reads as one rather than as
	// "ESCO%20dataset%20-%20v1.2.1".
	name := filepath.Base(from)

	if plain, err := url.PathUnescape(name); err == nil {
		name = plain
	}

	fmt.Fprintf(w, "Downloading %s\n", name)

	counted := &progress{out: w, total: res.ContentLength, every: 4 * time.Second}

	/*
	 * One byte more than allowed is read, so that "exactly the limit" and
	 * "more than the limit" can be told apart. A server that does not say how
	 * big the file is, or says it wrongly, is stopped here rather than being
	 * allowed to fill the disk.
	 */
	into := io.MultiWriter(file, counted)
	if sum != nil {
		into = io.MultiWriter(file, counted, sum)
	}

	if _, err := io.Copy(into, io.LimitReader(res.Body, most+1)); ctx.Err() != nil {
		return ErrPaused
	} else if err != nil {
		return fmt.Errorf("downloading %s: %w", from, err)
	}

	if counted.done > most {
		return fmt.Errorf("%s is larger than the %s it may be; nothing was installed",
			filepath.Base(from), readable(most))
	}

	/*
	 * All of it, not most of it.
	 *
	 * A copy that ends without an error is not a complete download: a
	 * connection dropped cleanly mid-file reads as end of stream. When the
	 * server said how big it is, that is the only check worth making, and it
	 * is the difference between a file that fails now and one that fails in
	 * three weeks with no explanation.
	 */
	if res.ContentLength > 0 && counted.done != res.ContentLength {
		return fmt.Errorf("%s stopped early: %s of %s",
			filepath.Base(from), readable(counted.done), readable(res.ContentLength))
	}

	/*
	 * And the bytes the release published, checked while it is still a part
	 * file. A file that is not the pinned one never wears the real name, not
	 * even for the moment between writing it and checking it: whatever was
	 * there before stays as it was.
	 */
	if sum != nil {
		got := hex.EncodeToString(sum.Sum(nil))

		if !strings.EqualFold(got, strings.TrimSpace(want.sum)) {
			return fmt.Errorf("%s is not the published file: its %s is %s, the release says %s; nothing was installed",
				name, want.algorithm, got, want.sum)
		}
	}

	if err := file.Sync(); err != nil {
		return fmt.Errorf("writing %s: %w", filepath.Base(to), err)
	}

	if err := file.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", filepath.Base(to), err)
	}

	if err := os.Rename(part, to); err != nil {
		return fmt.Errorf("putting %s in place: %w", filepath.Base(to), err)
	}

	fmt.Fprintf(w, "Downloaded %s\n", readable(counted.done))

	return nil
}

// allowed refuses anything that is not HTTPS to a project's own release host.
func allowed(raw string) error {
	at, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%q is not an address", raw)
	}

	if at.Scheme != "https" {
		return fmt.Errorf("refusing to fetch over %s; only https", at.Scheme)
	}

	host := at.Hostname()

	if allowedHosts[host] {
		return nil
	}

	for _, suffix := range allowedSuffixes {
		if strings.HasSuffix(host, suffix) {
			return nil
		}
	}

	return fmt.Errorf("refusing to fetch from %s: not a project this installs from", host)
}

// leaving counts who asked for the downloads under way to end.
var leaving atomic.Int32

/*
 * StopDownloads ends the downloads this program makes itself, now and until
 * the returned function is called, with ErrPaused.
 *
 * For setup being closed, which then takes away what it installed. Waited
 * for instead, Ollama's archive outlived that wait on a slower line, and was
 * unpacked behind a setup that had already said nothing was changed.
 */
func StopDownloads() (again func()) {
	leaving.Add(1)

	return func() { leaving.Add(-1) }
}

// Stopper is a writer whose owner may end the download it is told about.
type Stopper interface{ Stopped() bool }

// endWhenAsked cancels a download once everything is told to end
// (StopDownloads) or the one it is told to says so.
func endWhenAsked(ctx context.Context, cancel func(), w io.Writer) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if askedToEnd(w) {
				cancel()

				return
			}
		}
	}
}

// askedToEnd is whether an install that says what it does to w is to end.
func askedToEnd(w io.Writer) bool {
	stopper, ok := w.(Stopper)

	return leaving.Load() > 0 || ok && stopper.Stopped()
}

// untilAsked reads for an install that may be asked to end meanwhile: an
// archive takes minutes to unpack on a slow disk.
type untilAsked struct {
	from io.Reader
	w    io.Writer
}

func (r untilAsked) Read(p []byte) (int, error) {
	if askedToEnd(r.w) {
		return 0, ErrPaused
	}

	return r.from.Read(p)
}

// progress reports how far a download has got.
type progress struct {
	out   io.Writer
	total int64
	done  int64
	every time.Duration
	last  time.Time
}

func (p *progress) Write(b []byte) (int, error) {
	p.done += int64(len(b))

	if time.Since(p.last) >= p.every {
		p.last = time.Now()

		if p.total > 0 {
			fmt.Fprintf(p.out, "  %s of %s\n", readable(p.done), readable(p.total))
		} else {
			fmt.Fprintf(p.out, "  %s\n", readable(p.done))
		}
	}

	return len(b), nil
}

func readable(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1fGB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0fMB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%dKB", n/1024)
	}
}

/*
 * unpackTarGz extracts an archive into a directory.
 *
 * Every entry's path is checked against the destination before anything is
 * written. An archive can name a file as ../../.bashrc, and an extractor that
 * simply joins the paths will cheerfully write it — the oldest bug in the
 * format, and the reason this is written out rather than shelled to tar.
 */
func unpackTarGz(archive, into string, strip int, w io.Writer) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}

	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("%s is not a gzip archive: %w", filepath.Base(archive), err)
	}

	defer gz.Close()

	return extractTar(gz, into, strip, w)
}

/*
 * unpackTarZst is the same for a tar compressed with zstd, which is how
 * Ollama publishes its Linux release.
 *
 * Decompressed here, in the program, as it is read (1.6.0). It used to be
 * handed to the unzstd program, and where that was missing setup asked for
 * the administrator password to install it: the only step between a new
 * machine and its first answer that needed root. The decoder is the zstd
 * package of github.com/klauspost/compress (see ADR 0011 for why a
 * dependency and why this one). The tar that comes out goes through the
 * same extractor as every other archive, which checks every entry's path;
 * nothing is written to disk in between.
 *
 * The window is bounded: the release uses 8 MB, and an archive that asks
 * for more than 64 MB of memory to be unpacked is refused instead of
 * obeyed.
 */
func unpackTarZst(archive, into string, strip int, w io.Writer) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}

	defer f.Close()

	z, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(mostZstdWindow))
	if err != nil {
		return fmt.Errorf("%s could not be read as a zstd archive: %w", filepath.Base(archive), err)
	}

	defer z.Close()

	if err := extractTar(untilAsked{z, w}, into, strip, w); err != nil {
		return fmt.Errorf("unpacking %s: %w", filepath.Base(archive), err)
	}

	/*
	 * To the end of the stream, not only to the end of the tar. A tar
	 * reader stops at the archive's end marker; the zstd frame's checksum
	 * comes after it, and a stream cut or changed there would otherwise
	 * pass as whole.
	 */
	if _, err := io.Copy(io.Discard, z); err != nil {
		return fmt.Errorf("%s is damaged: %w", filepath.Base(archive), err)
	}

	return nil
}

// mostZstdWindow is the largest window an archive may ask the decoder for.
const mostZstdWindow = 64 << 20

// extractTar is the part that checks every path, whatever decompressed it.
func extractTar(from io.Reader, into string, strip int, w io.Writer) error {
	if err := os.MkdirAll(into, 0o755); err != nil {
		return err
	}

	reader := tar.NewReader(from)
	files := 0

	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}

		if err != nil {
			return err
		}

		name := stripLeading(header.Name, strip)
		if name == "" {
			continue
		}

		target, err := safeJoin(into, name)
		if err != nil {
			return err
		}

		if err := reallyInside(into, target); err != nil {
			return err
		}

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := writeEntry(target, reader, header.FileInfo().Mode()); err != nil {
				return err
			}

			files++
		case tar.TypeSymlink:
			// Only within the destination, for the same reason as above. An
			// absolute target joined to a folder looks inside on paper, so it
			// is never made at all.
			if filepath.IsAbs(header.Linkname) {
				continue
			}

			if _, err := safeJoin(into, filepath.Join(filepath.Dir(name), header.Linkname)); err != nil {
				continue
			}

			_ = os.Remove(target)
			_ = os.Symlink(header.Linkname, target)
		}
	}

	fmt.Fprintf(w, "Unpacked %d files into %s\n", files, into)

	return nil
}

// unpackZip is the same for the projects that ship a zip.
func unpackZip(archive, into string, strip int, w io.Writer) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}

	defer r.Close()

	if err := os.MkdirAll(into, 0o755); err != nil {
		return err
	}

	files := 0

	for _, entry := range r.File {
		name := stripLeading(entry.Name, strip)
		if name == "" || strings.HasSuffix(entry.Name, "/") {
			continue
		}

		target, err := safeJoin(into, name)
		if err != nil {
			return err
		}

		if err := reallyInside(into, target); err != nil {
			return err
		}

		body, err := entry.Open()
		if err != nil {
			return err
		}

		err = writeEntry(target, untilAsked{body, w}, entry.Mode())

		body.Close()

		if err != nil {
			return err
		}

		files++
	}

	fmt.Fprintf(w, "Unpacked %d files into %s\n", files, into)

	return nil
}

func writeEntry(target string, from io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}

	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}

	defer out.Close()

	_, err = io.Copy(out, io.LimitReader(from, mostBytes))

	return err
}

/*
 * safeJoin refuses a path that would land outside the destination.
 *
 * An archive can name an entry ../../.bashrc, and an extractor that joins the
 * paths without checking writes it. This is the oldest bug in the format and it
 * is still found in new code every year.
 */
func safeJoin(into, name string) (string, error) {
	target := filepath.Join(into, name)

	rel, err := filepath.Rel(into, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive entry %q would write outside %s", name, into)
	}

	return target, nil
}

/*
 * reallyInside is safeJoin for the disk as it is now, links included.
 *
 * safeJoin looks at the name alone. A link unpacked earlier can still point a
 * later name elsewhere: "x" a link to ".", "x/y" a link to "..", then
 * "x/y/file" is one level above the destination although every name is
 * inside on paper. So the deepest part of the target's path that already
 * exists is resolved, links and all, and must still be inside; and a link
 * already standing where a file or folder goes is removed rather than
 * written through.
 */
func reallyInside(into, target string) error {
	root, err := filepath.EvalSymlinks(into)
	if err != nil {
		return err
	}

	if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(target); err != nil {
			return err
		}
	}

	existing := filepath.Dir(target)
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}

		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}

		existing = parent
	}

	real, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return fmt.Errorf("archive entry %s: %w", target, err)
	}

	rel, err := filepath.Rel(root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("archive entry %s would write outside %s through a link", target, into)
	}

	return nil
}

// stripLeading removes the first n path components, which is how these archives
// are shipped: everything inside one directory named after the release.
func stripLeading(name string, n int) string {
	name = filepath.Clean(strings.TrimPrefix(name, "./"))

	for i := 0; i < n; i++ {
		slash := strings.Index(name, "/")
		if slash < 0 {
			return ""
		}

		name = name[slash+1:]
	}

	return name
}

/*
 * ClearHalfFinished removes what an interrupted install left behind.
 *
 * Closing the window during a download used to be permanent: the part file did
 * not exist, so the truncated download wore the real name and every check
 * agreed it was installed. Part files fix that going forward and they
 * accumulate — one per interrupted attempt — so somebody who closed setup
 * three times has three of them and no idea what they are.
 *
 * Called at startup rather than at install time, because the moment worth
 * cleaning up is the one after the interruption rather than the one before the
 * next attempt: a person who never tries again should not be left carrying a
 * gigabyte of nothing.
 */
func ClearHalfFinished() (removed int, freed int64) {
	/*
	 * The downloaded archives first, which live in the temp directory.
	 *
	 * Ollama arrives as a 1.3GB compressed tar that is unpacked and deleted,
	 * and the deleting is a deferred call — so it happens on every ordinary
	 * path and on none of the ones that matter here. A process killed during
	 * an install, or a machine turned off, leaves two gigabytes in /tmp that
	 * nothing afterwards was looking for.
	 *
	 * By this program's own prefix and nothing else: a sweep of /tmp by
	 * pattern is how somebody else's work gets deleted. Under the old name
	 * too, for what a run from before the rename left.
	 */
	for _, prefix := range []string{"pn-scripts-assistant-*", "pn-brain-*"} {
		archives, err := filepath.Glob(filepath.Join(os.TempDir(), prefix))
		if err != nil {
			continue
		}

		for _, at := range archives {
			info, err := os.Stat(at)
			if err != nil || info.IsDir() {
				continue
			}

			if os.RemoveAll(at) == nil {
				removed++
				freed += info.Size()
			}
		}
	}

	home, err := account.Home()
	if err != nil {
		return removed, freed
	}

	folders, size := clearAside(filepath.Join(home, ".local", asideName))
	removed, freed = removed+folders, freed+size

	folders, size = clearAside(filepath.Join(home, ".local", "src", "whisper.cpp"+halfName))
	removed, freed = removed+folders, freed+size

	// Windows unpacks beside the folder Ollama lives in (placeOllamaFolder).
	if into := ownOllamaFolder(); into != "" {
		folders, size = clearAside(into + ".new-")
		removed, freed = removed+folders, freed+size
	}

	// Where this program puts things it downloads, and nowhere else. A sweep
	// for "*.part" across a home directory would delete somebody's own files.
	for _, dir := range []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".local", "share", "piper"),

		// The voices land a directory deeper than piper itself, and three of
		// them are fetched in a row — so an interrupted install leaves its
		// half-written file here rather than in the directory above.
		filepath.Join(home, ".local", "share", "piper", "voices"),
		filepath.Join(home, ".local", "src", "whisper.cpp", "models"),
	} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".part") {
				continue
			}

			at := filepath.Join(dir, e.Name())

			info, err := e.Info()
			if err == nil {
				freed += info.Size()
			}

			if os.Remove(at) == nil {
				removed++
			}
		}
	}

	return removed, freed
}
