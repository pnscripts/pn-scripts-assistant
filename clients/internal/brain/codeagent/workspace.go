/*
 * Package codeagent is the assistant's own coding agent: one task, one
 * folder its person chose, a model on this computer or one reached with the
 * person's own key, and nothing written into that folder until its person
 * accepts what it did.
 *
 * The agent never works in the folder itself. It works in a copy (a
 * Workspace) inside the assistant's own data: it reads and writes files
 * there through the program's own tools, which open every path beneath the
 * copy and refuse one that leads out of it (os.Root), and every command
 * started there, the tests the program runs included, is held by the
 * kernel to writing in the copy (package sandbox, Landlock) where this
 * computer can do that. What changed is read from the copy afterwards and
 * shown as a difference; accepting writes exactly those files into the
 * folder, after checking that nobody changed them there meanwhile, and
 * keeps what was there before so that the change can be taken back.
 */
package codeagent

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Limits of a working copy: a folder bigger than this is not a project to
// copy whole, and the person is asked for the project's own folder.
// Variables only so that a test can make a small folder too big.
var (
	MostFiles       = 20000
	MostBytes int64 = 512 << 20
)

// ErrTooBig is why a folder was not copied.
var ErrTooBig = errors.New("the folder is too big for a working copy")

/*
 * skipped are folders never copied: a version control store (the agent
 * does not commit, and a copy of .git is most of a project's size), and
 * caches a language writes for itself.
 */
var skipped = map[string]bool{
	".git": true, ".hg": true, ".svn": true,
	"__pycache__": true, ".pytest_cache": true, ".mypy_cache": true, ".ruff_cache": true,
}

/*
 * linked are dependency folders that are shown to the copy as they are, by
 * a link to the folder's own, when the kernel holds commands to writing in
 * the copy: they are read by the tests and never written, and are often
 * larger than the project. Where the kernel cannot hold commands they are
 * copied like everything else, so that nothing started in the copy can
 * write through a link into the person's folder.
 */
var linked = map[string]bool{"node_modules": true, ".venv": true, "venv": true, "vendor": true}

// Base is what the folder held when the copy was made.
type Base struct {
	// Folder is the person's folder, Work the copy.
	Folder string `json:"folder"`
	Work   string `json:"work"`

	// Files is every regular file copied, by its path with forward
	// slashes, and the SHA-256 of what it held.
	Files map[string]string `json:"files"`

	// Modes keeps each file's permission bits.
	Modes map[string]fs.FileMode `json:"modes"`

	// Linked are the folders shown by a link, Skipped what was left out
	// (folders by name, links that lead out of the folder).
	Linked  []string `json:"linked,omitempty"`
	Skipped []string `json:"skipped,omitempty"`

	Bytes int64 `json:"bytes"`
}

// Hash is the SHA-256 of b, as the base keeps it.
func Hash(b []byte) string {
	sum := sha256.Sum256(b)

	return hex.EncodeToString(sum[:])
}

/*
 * Copy makes work a copy of folder. work must not exist yet; link says
 * whether dependency folders may be shown by a link to the folder's own:
 * only when the kernel holds everything started in the copy to writing in
 * it (sandbox.Enabled), and never for another agent, which is not held.
 */
func Copy(folder, work string, link bool) (Base, error) {
	b := Base{Folder: folder, Work: work, Files: map[string]string{}, Modes: map[string]fs.FileMode{}}

	if strings.HasPrefix(work+string(filepath.Separator), folder+string(filepath.Separator)) {
		return b, errors.New("the working copy cannot be inside the folder it copies")
	}

	if err := os.Mkdir(work, 0o700); err != nil {
		return b, err
	}

	count := 0

	cargo := false
	if _, err := os.Stat(filepath.Join(folder, "Cargo.toml")); err == nil {
		cargo = true
	}

	err := filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == folder {
				return err
			}

			rel, _ := filepath.Rel(folder, p)
			b.Skipped = append(b.Skipped, filepath.ToSlash(rel))

			if d != nil && d.IsDir() {
				return fs.SkipDir
			}

			return nil
		}

		if p == folder {
			return nil
		}

		rel, _ := filepath.Rel(folder, p)
		slash := filepath.ToSlash(rel)
		to := filepath.Join(work, rel)

		switch {
		case d.IsDir():
			name := d.Name()

			if skipped[name] || (cargo && slash == "target") {
				b.Skipped = append(b.Skipped, slash)

				return fs.SkipDir
			}

			if linked[name] && link {
				if err := os.Symlink(p, to); err != nil {
					return err
				}

				b.Linked = append(b.Linked, slash)

				return fs.SkipDir
			}

			return os.Mkdir(to, 0o700)

		case d.Type()&fs.ModeSymlink != 0:
			// A link is kept only when it leads to somewhere inside the
			// folder, written as it was (relative); one that leads out is
			// left out, so nothing in the copy reaches the rest of the disk.
			target, err := os.Readlink(p)
			if err != nil || filepath.IsAbs(target) || !inside(path.Join(path.Dir(slash), filepath.ToSlash(target))) {
				b.Skipped = append(b.Skipped, slash)

				return nil
			}

			return os.Symlink(target, to)

		case d.Type().IsRegular() && secret(slash):
			// What looks like a password or a key stays out of the copy:
			// a test the agent wrote could print it to the model otherwise.
			b.Skipped = append(b.Skipped, slash)

			return nil

		case d.Type().IsRegular():
			info, err := d.Info()
			if err != nil {
				b.Skipped = append(b.Skipped, slash)

				return nil
			}

			count++
			b.Bytes += info.Size()

			if count > MostFiles || b.Bytes > MostBytes {
				return fmt.Errorf("%w: more than %d files or %d MB; choose the project's own folder", ErrTooBig, MostFiles, MostBytes>>20)
			}

			sum, err := copyFile(p, to, info.Mode().Perm())
			if err != nil {
				return err
			}

			b.Files[slash] = sum
			b.Modes[slash] = info.Mode().Perm()

			return nil

		default:
			// Sockets, pipes and devices are not a project's files.
			b.Skipped = append(b.Skipped, slash)

			return nil
		}
	})
	if err != nil {
		os.RemoveAll(work)

		return b, err
	}

	sort.Strings(b.Skipped)
	sort.Strings(b.Linked)

	return b, nil
}

// inside is whether a slash path, already joined, stays beneath the root.
func inside(p string) bool {
	p = path.Clean(p)

	return p != ".." && !strings.HasPrefix(p, "../") && !path.IsAbs(p)
}

func copyFile(from, to string, mode fs.FileMode) (string, error) {
	in, err := os.Open(from)
	if err != nil {
		return "", err
	}
	defer in.Close()

	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode|0o200)
	if err != nil {
		return "", err
	}

	h := sha256.New()

	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		out.Close()

		return "", err
	}

	if err := out.Close(); err != nil {
		return "", err
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

/*
 * Clean is a path the agent named, made the copy's own: forward slashes,
 * relative, without "..", and not inside a folder that was left out or is
 * shown by a link (those are not the agent's to write). The second answer
 * says why it is refused.
 */
func (b Base) Clean(name string) (string, error) {
	name = strings.TrimSpace(filepath.ToSlash(name))
	name = strings.TrimPrefix(name, "./")

	if name == "" || name == "." {
		return ".", nil
	}

	if path.IsAbs(name) || filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
		return "", fmt.Errorf("%q: give the path inside the folder, not a full path", name)
	}

	clean := path.Clean(name)
	if !inside(clean) {
		return "", fmt.Errorf("%q leads out of the folder", name)
	}

	// Every part of the path, whatever its case: on a disk that does not
	// tell .GIT from .git, .GIT/hooks is the project's .git.
	lower := strings.ToLower(clean)

	for _, part := range strings.Split(lower, "/") {
		if skipped[part] {
			return "", fmt.Errorf("%q is not part of the working copy", name)
		}
	}

	for _, l := range append(append([]string{}, b.Linked...), b.Skipped...) {
		l = strings.ToLower(l)

		if lower == l || strings.HasPrefix(lower, l+"/") {
			return "", fmt.Errorf("%q is not part of the working copy", name)
		}
	}

	return clean, nil
}

/*
 * secret is a file name that looks like it holds a password or a key: the
 * agent is not given what it holds, whichever model it works with (an
 * example file, .env.example, is).
 */
func secret(rel string) bool {
	name := strings.ToLower(path.Base(rel))

	switch {
	case name == ".env" || (strings.HasPrefix(name, ".env.") && !strings.HasSuffix(name, ".example") &&
		!strings.HasSuffix(name, ".sample") && !strings.HasSuffix(name, ".dist")):
		return true
	case name == ".netrc" || name == ".npmrc" || name == ".pypirc" || name == ".pgpass" || name == ".git-credentials":
		return true
	case strings.HasPrefix(name, "id_rsa") || strings.HasPrefix(name, "id_ed25519") || strings.HasPrefix(name, "id_ecdsa") || strings.HasPrefix(name, "id_dsa"):
		return true
	}

	for _, ext := range []string{".p12", ".pfx", ".jks", ".keystore"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}

	// A key or certificate: a test's own (testdata, fixtures) is code.
	if strings.HasSuffix(name, ".pem") || strings.HasSuffix(name, ".key") {
		for _, part := range strings.Split(strings.ToLower(rel), "/") {
			switch part {
			case "testdata", "test", "tests", "fixtures", "__fixtures__", "spec":
				return false
			}
		}

		return true
	}

	return false
}

// Secrets is the files left out of the copy because they look like they
// hold passwords or keys.
func (b Base) Secrets() []string {
	var out []string

	for _, p := range b.Skipped {
		if secret(p) {
			out = append(out, p)
		}
	}

	return out
}
