package account

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

/*
 * ErrTheAccounts is a test about to write into the account it runs under,
 * or onto a drive plugged into the computer.
 *
 * The second wall after the move (away.go). The move makes every folder a
 * test asks for a scratch one; the tripwire catches a path that did not
 * come from asking: written into a test, read from a variable nobody
 * moved, or found by looking around the computer, which is what the
 * program does to find a brain. On 08.12.2026 a test's run before its fix
 * was in wrote the place of a brain into the owner's settings; with this
 * in, such a run stops instead.
 */
var ErrTheAccounts = errors.New("a test was about to write into the account it runs under")

/*
 * Refused reports whether a test binary may not write path: anything
 * under the account's real home, and anything on the folders drives are
 * plugged in at, unless it is in the temporary folder, the scratch folder
 * the account was moved to or the folder the test started in. Links are
 * followed as far as the path exists, so a link in a test's own folder
 * that leads into the account is the account.
 *
 * Outside a test binary it is always nil: the program writes where it is
 * told.
 */
func Refused(path string) error {
	if !away.yes || path == "" {
		return nil
	}

	at := resolved(path)

	for _, own := range []string{os.TempDir(), away.root, away.startedIn} {
		if own != "" && within(at, resolved(own)) && !holdsAHome(resolved(own)) {
			return nil
		}
	}

	for _, home := range away.realHomes {
		if within(at, resolved(home)) {
			return fmt.Errorf("%w: %s is in its home folder", ErrTheAccounts, path)
		}
	}

	if runtime.GOOS == "windows" {
		system := os.Getenv("SystemDrive")
		if system == "" {
			system = "C:"
		}

		if onAnotherLetter(at, system) {
			return fmt.Errorf("%w: %s is on a drive plugged into this computer", ErrTheAccounts, path)
		}
	}

	for _, drives := range driveFolders() {
		if within(at, resolved(drives)) {
			return fmt.Errorf("%w: %s is on a drive plugged into this computer", ErrTheAccounts, path)
		}
	}

	return nil
}

/*
 * Guard stops a test binary that is about to write path into the account
 * (Refused): for the writers every setting and note of the program goes
 * through, so a write whose error a caller ignores still fails the run.
 * Outside a test binary it does nothing.
 */
func Guard(path string) {
	if err := Refused(path); err != nil {
		panic(err)
	}
}

/*
 * holdsAHome reports whether dir is a real home folder or above one: a
 * test started by hand in its home, or with the temporary folder set to
 * it, is not given the whole account as its own.
 */
func holdsAHome(dir string) bool {
	/*
	 * Every home the account has, anywhere under dir, but one a test made
	 * in a folder of its own in the temporary folder (t.TempDir, named for
	 * the test) and handed on, as package staysaway does (CI 15.12.2026,
	 * Windows). A home the account started with that is not the listed
	 * one is the account's wherever it lies (review 16.1).
	 */
	for _, home := range away.realHomes {
		h := resolved(home)
		if h == dir || within(h, dir) && (home == away.listedHome || !madeByATest(h)) {
			return true
		}
	}

	return false
}

// madeByATest reports whether path lies in a folder go test made for a
// test in the temporary folder (TestName123456789/...).
func madeByATest(path string) bool {
	temp := resolved(os.TempDir())
	if !within(path, temp) || path == temp {
		return false
	}

	rel, err := filepath.Rel(temp, path)
	if err != nil {
		return false
	}

	first := strings.Split(filepath.ToSlash(rel), "/")[0]

	return strings.HasPrefix(first, "Test") && first != rel
}

// driveFolders are where this system mounts drives somebody plugs in.
func driveFolders() []string {
	switch runtime.GOOS {
	case "windows":
		return nil
	case "darwin", "ios":
		return []string{"/Volumes"}
	}

	return []string{"/run/media", "/media", "/mnt"}
}

/*
 * resolved is path made absolute and its links followed for the part of
 * it that exists; what does not exist yet is put back on as written.
 */
func resolved(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}

	rest := ""
	at := abs

	for {
		if real, err := filepath.EvalSymlinks(at); err == nil {
			return filepath.Join(real, rest)
		}

		up := filepath.Dir(at)
		if up == at {
			return abs
		}

		rest = filepath.Join(filepath.Base(at), rest)
		at = up
	}
}

// within reports whether path is dir or under it.
func within(path, dir string) bool {
	if runtime.GOOS == "windows" {
		path, dir = strings.ToLower(path), strings.ToLower(dir)
	}

	if path == dir {
		return true
	}

	return strings.HasPrefix(path, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

/*
 * onAnotherLetter reports whether a Windows path is on another drive than
 * the system's (a stick is E:, F:, ...) or on a share (\\server\share).
 * Written out by hand, so it says the same on every system it is tested on.
 */
func onAnotherLetter(path, system string) bool {
	if strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") {
		return true
	}

	if len(path) < 2 || path[1] != ':' {
		return false
	}

	return !strings.EqualFold(path[:2], system)
}
