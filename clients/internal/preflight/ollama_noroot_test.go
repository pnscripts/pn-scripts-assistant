package preflight

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

/*
 * No root on the way to the first answer (1.6.0, ADR 0011).
 *
 * The Ollama release is a tar compressed with zstd. It used to be handed to
 * the unzstd program, and on a machine without that program setup asked for
 * the administrator password to install it: the one step of a first run that
 * needed root. It is decompressed in the program now. These tests run on a
 * machine with no other program at all on its PATH: no unzstd, no sudo, no
 * pkexec, no apt.
 */

type entry struct {
	name, body, link string
	mode             int64
}

// aTarZst is a small archive made the way the release is.
func aTarZst(t *testing.T, entries []entry) []byte {
	t.Helper()

	var plain bytes.Buffer

	w := tar.NewWriter(&plain)

	for _, e := range entries {
		header := &tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(e.body)), Typeflag: tar.TypeReg}

		switch {
		case e.link != "":
			header.Typeflag, header.Linkname, header.Size = tar.TypeSymlink, e.link, 0
		case strings.HasSuffix(e.name, "/"):
			header.Typeflag, header.Size = tar.TypeDir, 0
		}

		if err := w.WriteHeader(header); err != nil {
			t.Fatal(err)
		}

		if header.Typeflag == tar.TypeReg {
			if _, err := w.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	var packed bytes.Buffer

	z, err := zstd.NewWriter(&packed)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := z.Write(plain.Bytes()); err != nil {
		t.Fatal(err)
	}

	if err := z.Close(); err != nil {
		t.Fatal(err)
	}

	return packed.Bytes()
}

func theRelease(t *testing.T) []byte {
	t.Helper()

	return aTarZst(t, []entry{
		{name: "bin/", mode: 0o755},
		{name: "bin/ollama", mode: 0o755, body: "#!/bin/sh\necho 'Warning: client version is " + pinnedNumber() + "'\n"},
		{name: "lib/ollama/", mode: 0o755},
		{name: "lib/ollama/libggml-base.so.0.0.0", mode: 0o644, body: strings.Repeat("library ", 4096)},
		{name: "lib/ollama/libggml-base.so", link: "libggml-base.so.0.0.0"},
	})
}

func TestOllamaIsUnpackedWithNoOtherProgramAndNoPassword(t *testing.T) {
	m := newMachine(t)

	release := theRelease(t)

	// The download, already checked: the recorder writes the archive where
	// Fetch would have put it.
	ollamaFetch = func(p Pinned, to string, w io.Writer) error {
		m.fetched = append(m.fetched, p)

		return os.WriteFile(to, release, 0o600)
	}

	var log strings.Builder

	if err := installOllama(&log); err != nil {
		t.Fatalf("on a machine with no unzstd and no way to ask for a password: %v\n%s", err, log.String())
	}

	for _, never := range []string{"sudo", "pkexec", "apt-get", "password", "unzstd"} {
		if strings.Contains(log.String(), never) {
			t.Errorf("the install said %q:\n%s", never, log.String())
		}
	}

	ours := filepath.Join(m.home, ".local", "bin", "ollama")

	info, err := os.Stat(ours)
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("the program is not there or cannot be run: %v, %v", info, err)
	}

	if got := ollamaBinaryVersion(ours); got != pinnedNumber() {
		t.Errorf("the unpacked program says it is %q, want %s", got, pinnedNumber())
	}

	lib := filepath.Join(m.home, ".local", "lib", "ollama")

	if body, err := os.ReadFile(filepath.Join(lib, "libggml-base.so.0.0.0")); err != nil || len(body) != 8*4096 {
		t.Errorf("the library was not unpacked whole: %d bytes, %v", len(body), err)
	}

	if target, err := os.Readlink(filepath.Join(lib, "libggml-base.so")); err != nil || target != "libggml-base.so.0.0.0" {
		t.Errorf("the link inside the archive was not kept: %q, %v", target, err)
	}

	if len(m.started) != 1 || m.started[0] != ours {
		t.Errorf("started %v, want %s once", m.started, ours)
	}

	if left, _ := filepath.Glob(filepath.Join(m.tmp, "pn-scripts-assistant-ollama-*")); len(left) > 0 {
		t.Errorf("left in the temporary folder: %v", left)
	}
}

// The decompression moved into the program; the check of every path did not
// move anywhere.
func TestAnArchiveThatNamesAPathOutsideIsStillRefused(t *testing.T) {
	for name, entries := range map[string][]entry{
		"a file above the folder": {
			{name: "bin/ollama", mode: 0o755, body: "#!/bin/sh\n"},
			{name: "../../outside.txt", mode: 0o644, body: "escaped"},
		},
		"through a link unpacked first": {
			{name: "x", link: "."},
			{name: "x/y", link: ".."},
			{name: "x/y/outside.txt", mode: 0o644, body: "escaped"},
		},
		"a link to an absolute place, then a file through it": {
			{name: "door", link: "/"},
			{name: "door/tmp/pn-outside.txt", mode: 0o644, body: "escaped"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			into := filepath.Join(root, "home", ".local")
			archive := filepath.Join(root, "release.tar.zst")

			if err := os.MkdirAll(into, 0o755); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(archive, aTarZst(t, entries), 0o600); err != nil {
				t.Fatal(err)
			}

			err := unpackTarZst(archive, into, 0, io.Discard)

			var found []string

			filepath.WalkDir(root, func(path string, d os.DirEntry, _ error) error {
				if d != nil && !d.IsDir() && strings.HasSuffix(path, "outside.txt") {
					found = append(found, path)
				}

				return nil
			})

			for _, path := range found {
				if rel, relErr := filepath.Rel(into, path); relErr != nil || strings.HasPrefix(rel, "..") {
					t.Errorf("a file was written outside the folder: %s (error %v)", path, err)
				}
			}

			if _, statErr := os.Stat("/tmp/pn-outside.txt"); statErr == nil {
				os.Remove("/tmp/pn-outside.txt")
				t.Error("a file was written through an absolute link")
			}

			if name != "a link to an absolute place, then a file through it" && err == nil {
				t.Error("the archive was unpacked without an error")
			}
		})
	}
}

// What is not a zstd stream, or one cut short, is an error and not a
// half-read archive taken for a whole one.
func TestADamagedArchiveIsAnErrorNotAnInstall(t *testing.T) {
	release := theRelease(t)

	for name, body := range map[string][]byte{
		"not zstd at all":                 []byte("<html>Not Found</html>"),
		"cut short":                       release[:len(release)/2],
		"one byte changed":                flipped(release, len(release)/2),
		"asks for far too large a window": {0x28, 0xb5, 0x2f, 0xfd, 0x00, 0xf8, 0x00, 0x00, 0x00},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			archive := filepath.Join(dir, "release.tar.zst")

			if err := os.WriteFile(archive, body, 0o600); err != nil {
				t.Fatal(err)
			}

			if err := unpackTarZst(archive, filepath.Join(dir, "into"), 0, io.Discard); err == nil {
				t.Error("it was unpacked without an error")
			}
		})
	}
}

func flipped(b []byte, at int) []byte {
	out := append([]byte{}, b...)
	out[at] ^= 0x40

	return out
}

/*
 * The recogniser is the one part that still needs the administrator
 * password (its build tools come from the system's packages). Where nobody
 * can be asked, on a machine with no terminal and no pkexec, that is said
 * in words; it used to end the program with a panic on an empty command.
 */
func TestTheRecogniserSaysSoWhereNobodyCanBeAskedForAPassword(t *testing.T) {
	m := newMachine(t)
	_ = m

	var log strings.Builder

	err := installWhisper(&log)
	if err == nil {
		t.Fatal("the recogniser was built on a machine with no build tools and no way to get them")
	}

	if !strings.Contains(err.Error(), "nowhere to ask for a password") || !strings.Contains(err.Error(), "apt-get install") {
		t.Errorf("the error does not say why, or what to run: %v", err)
	}
}

/*
 * Nothing a first answer needs asks for the administrator password: every
 * requirement that does is optional, and the page says so on its card.
 * And no requirement that is not marked as needing root runs sudo or pkexec.
 */
func TestNothingTheFirstAnswerNeedsAsksForAPassword(t *testing.T) {
	needing := 0

	for _, r := range Requirements() {
		if r.NeedsRoot {
			needing++

			if !r.Optional {
				t.Errorf("%s is needed to start and asks for the administrator password", r.Name)
			}
		}

		if r.InstallCmd == nil {
			continue
		}

		argv := r.InstallCmd()
		if len(argv) == 0 {
			continue
		}

		switch argv[0] {
		case "sudo", "pkexec", "su", "doas":
			if !r.NeedsRoot {
				t.Errorf("%s runs %s and is not marked as needing the administrator password", r.Name, argv[0])
			}

			if !r.Optional {
				t.Errorf("%s is needed to start and runs %s", r.Name, argv[0])
			}
		}
	}

	if runtime.GOOS == "linux" && needing == 0 {
		t.Error("no requirement is marked as needing the password; this test is not looking at the real list")
	}
}

// And the three a first answer needs are installed by the program itself,
// into the person's own folders.
func TestWhatTheFirstAnswerNeedsIsInstalledForOnePerson(t *testing.T) {
	needed := 0

	for _, r := range Requirements() {
		if r.Optional {
			continue
		}

		needed++

		if !r.Installable() {
			t.Errorf("%s is needed to start and setup cannot install it", r.Name)
		}

		if r.InstallCmd != nil {
			if argv := r.InstallCmd(); len(argv) == 0 || argv[0] != "ollama" {
				t.Errorf("%s is installed by running %v, want the ollama program this installs", r.Name, argv)
			}
		}
	}

	if needed != 3 {
		t.Errorf("%d requirements are needed to start, want Ollama, a chat model and the embedding model", needed)
	}
}

// Ollama counts as installed once its command is there, so the command comes
// last: an unpacking that breaks off leaves none, and nothing else either.
func TestAnUnpackingCutShortLeavesNoOllama(t *testing.T) {
	m := newMachine(t)

	// It breaks off at its third entry, with the command unpacked already.
	release := aTarZst(t, []entry{
		{name: "bin/ollama", mode: 0o755, body: "#!/bin/sh\n"},
		{name: "lib/ollama/one.so", mode: 0o644, body: "library"},
		{name: "../outside", mode: 0o644, body: "refused"},
	})

	ollamaFetch = func(_ Pinned, to string, _ io.Writer) error { return os.WriteFile(to, release, 0o600) }

	if err := installOllama(io.Discard); err == nil {
		t.Fatal("an archive that breaks off was installed")
	}

	local := filepath.Join(m.home, ".local")

	for _, at := range []string{"bin/ollama", "lib/ollama"} {
		if _, err := os.Lstat(filepath.Join(local, at)); err == nil {
			t.Errorf("%s was left", at)
		}
	}

	if left, _ := filepath.Glob(filepath.Join(local, asideName+"*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// The command is put in place last, and nothing is when one place is refused.
func TestTheCommandIsPutInPlaceLast(t *testing.T) {
	for name, spoil := range map[string]func(local, outside string) error{
		"a library cannot be placed": func(local, _ string) error {
			return os.MkdirAll(filepath.Join(local, "lib", "ollama", "libggml-base.so.0.0.0", "in-the-way"), 0o755)
		},
		"the command's folder leads elsewhere": func(local, outside string) error {
			if err := os.RemoveAll(filepath.Join(local, "bin")); err != nil {
				return err
			}

			return os.Symlink(outside, filepath.Join(local, "bin"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			local, outside := filepath.Join(t.TempDir(), ".local"), t.TempDir()
			archive := filepath.Join(t.TempDir(), "release.tar.zst")

			if err := os.WriteFile(archive, theRelease(t), 0o600); err != nil {
				t.Fatal(err)
			}

			if err := os.MkdirAll(local, 0o755); err != nil {
				t.Fatal(err)
			}

			if err := spoil(local, outside); err != nil {
				t.Fatal(err)
			}

			if err := unpackAside(archive, local, io.Discard); err == nil {
				t.Fatal("it was put in place")
			}

			if _, err := os.Stat(filepath.Join(local, "bin", "ollama")); err == nil {
				t.Error("the command is there without its libraries")
			}

			// Refused before the first move, nothing at all is left.
			if _, err := os.Lstat(filepath.Join(local, "lib")); err == nil && strings.HasPrefix(name, "the command's") {
				t.Error("the libraries were left")
			}
		})
	}
}

// What a killed unpacking left goes at the next start; one that another
// process is at stays.
func TestAKilledUnpackingIsClearedAtTheNextStart(t *testing.T) {
	m := newMachine(t)

	local := filepath.Join(m.home, ".local")
	gone := filepath.Join(local, asideName+"999999999-1", "lib")
	busy := filepath.Join(local, asideName+strconv.Itoa(os.Getpid())+"-1")

	// And the same of a clone of whisper.cpp.
	clone := filepath.Join(local, "src", "whisper.cpp"+halfName)

	defer func() {
		if _, err := os.Stat(clone + "999999999"); err == nil {
			t.Error("the clone of a process that ended is still there")
		}

		if _, err := os.Stat(clone + strconv.Itoa(os.Getpid())); err != nil {
			t.Error("a clone under way was removed")
		}
	}()

	for _, dir := range []string{gone, busy, clone + "999999999", clone + strconv.Itoa(os.Getpid())} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(gone, "x"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}

	if removed, freed := ClearHalfFinished(); removed < 1 || freed < 5 {
		t.Errorf("cleared %d, %d bytes", removed, freed)
	}

	if _, err := os.Stat(filepath.Dir(gone)); err == nil {
		t.Error("what the killed one left is still there")
	}

	if _, err := os.Stat(busy); err != nil {
		t.Error("another process's was taken away")
	}
}

// Setup that is closed while Ollama is being unpacked ends the unpacking and
// leaves nothing of it.
func TestAnUnpackingEndsWhenItIsAskedTo(t *testing.T) {
	local := filepath.Join(t.TempDir(), ".local")
	archive := filepath.Join(t.TempDir(), "release.tar.zst")

	if err := os.WriteFile(archive, theRelease(t), 0o600); err != nil {
		t.Fatal(err)
	}

	reader := &endsLater{}
	reader.stop.Store(true)

	if err := unpackAside(archive, local, reader); !errors.Is(err, ErrPaused) {
		t.Errorf("it ended with %v", err)
	}

	if left, _ := os.ReadDir(local); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// Nor is the next command of an install started once it is to end.
func TestNoCommandStartsOnceAnInstallIsToEnd(t *testing.T) {
	reader := &endsLater{}
	reader.stop.Store(true)

	if err := run(reader, []string{"no-such-command-here"}); !errors.Is(err, ErrPaused) {
		t.Errorf("it ended with %v", err)
	}
}

// A clone or a compile under way ends when setup is closed, with what it
// started, and not after its minutes are over.
func TestACloneUnderWayEndsWhenAsked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the recogniser is not built there")
	}

	bin := t.TempDir()
	child := filepath.Join(bin, "child")

	// A git that starts another program and waits for it, as git does.
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nsleep 60 &\necho $! > "+child+"\nwait\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	w, began := &endsLater{}, time.Now()

	go func() {
		for range 100 {
			if raw, err := os.ReadFile(child); err == nil && len(raw) > 0 {
				break
			}

			time.Sleep(50 * time.Millisecond)
		}

		w.stop.Store(true)
	}()

	if err := run(w, []string{"git", "clone"}); !errors.Is(err, ErrPaused) {
		t.Errorf("it ended with %v", err)
	}

	if took := time.Since(began); took > 15*time.Second {
		t.Errorf("it took %s", took)
	}

	raw, err := os.ReadFile(child)
	if err != nil {
		t.Fatal(err)
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}

	for tries := 0; processAlive(pid); tries++ {
		if tries == 40 {
			t.Fatal("what it started goes on")
		}

		time.Sleep(50 * time.Millisecond)
	}
}
