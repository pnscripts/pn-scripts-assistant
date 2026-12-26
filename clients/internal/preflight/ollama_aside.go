package preflight

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// asideName begins the folder Ollama's archive is unpacked in; the number of
// the process that made it follows.
const asideName = ".pn-scripts-assistant-ollama-"

/*
 * unpackAside unpacks Ollama's archive in a folder of its own beside the
 * place it will live, and moves it there only once it is whole, the program
 * itself last.
 *
 * Unpacked straight into place, a program that was closed meanwhile left the
 * command without its libraries: from then on Ollama counted as installed,
 * and nothing repaired it.
 */
func unpackAside(archive, into string, w io.Writer) error {
	if err := os.MkdirAll(into, 0o755); err != nil {
		return err
	}

	aside, err := os.MkdirTemp(into, asideName+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(aside)

	if err := unpackTarZst(archive, aside, 0, w); err != nil {
		return err
	}

	if askedToEnd(w) {
		return ErrPaused
	}

	var files []string

	err = filepath.WalkDir(aside, func(at string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			name, _ := filepath.Rel(aside, at)
			files = append(files, name)
		}

		return err
	})
	if err != nil {
		return err
	}

	program := filepath.Join("bin", "ollama")

	if at := slices.Index(files, program); at >= 0 {
		files = append(slices.Delete(files, at, at+1), program)
	}

	// Every place is looked at before anything is moved: a refusal of the
	// last one would leave gigabytes of the others behind.
	targets := make([]string, len(files))

	for i, name := range files {
		if targets[i], err = safeJoin(into, name); err != nil {
			return err
		}

		if err := reallyInside(into, targets[i]); err != nil {
			return err
		}
	}

	for i, name := range files {
		target := targets[i]

		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}

		if err := os.Rename(filepath.Join(aside, name), target); err != nil {
			return err
		}
	}

	return nil
}

// clearAside removes the folders that begin so, which an unpacking left that
// was cut short, unless the process it belongs to is still at it.
func clearAside(begins string) (removed int, freed int64) {
	left, _ := filepath.Glob(begins + "*")

	for _, at := range left {
		number, _, _ := strings.Cut(strings.TrimPrefix(at, begins), "-")

		pid, err := strconv.Atoi(number)
		if err != nil || processAlive(pid) {
			continue
		}

		var bytes int64

		_ = filepath.WalkDir(at, func(_ string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				if info, err := entry.Info(); err == nil {
					bytes += info.Size()
				}
			}

			return nil
		})

		if os.RemoveAll(at) == nil {
			removed++
			freed += bytes
		}
	}

	return removed, freed
}
