package account

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

/*
 * The copy from the Microsoft Store.
 *
 * It runs in a package, and Windows gives a package a private AppData: a file
 * the program makes there is put into the package's own folder, and that
 * folder is deleted when the program is removed (Microsoft, "Understanding how
 * packaged desktop apps run on Windows", read 26.12.2026). The brain is in
 * .local\share in the home folder and stays; its key and the note of where it
 * is were in AppData. Removing the program and installing it again would have
 * left a brain that opens only with its recovery key.
 *
 * So in a package the settings folder is .config in the home folder, which
 * Windows leaves alone. Only what can be made again stays in AppData, and is
 * named there by where it really is: a program started from here does not see
 * the private AppData in the place of the ordinary one, so an Ollama put there
 * by its ordinary name ran and found its own files missing.
 */
var inPackage = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil || runtime.GOOS != "windows" {
		return ""
	}

	return familyOf(exe)
})

/*
 * familyOf is the package a program belongs to, by the folder it is run from:
 * Windows installs packages into ...\WindowsApps\Name_Version_System_Resource_Publisher
 * and nobody else can write there. The family is the first and the last of
 * these, the name of its folder in AppData. Empty for a program in no package.
 */
func familyOf(exe string) string {
	folders := strings.Split(strings.ReplaceAll(exe, `\`, "/"), "/")

	for i, folder := range folders[:len(folders)-1] {
		if !strings.EqualFold(folder, "WindowsApps") {
			continue
		}

		if name := strings.Split(folders[i+1], "_"); len(name) == 5 && strings.Count(name[1], ".") == 3 {
			return name[0] + "_" + name[4]
		}
	}

	return ""
}

// Packaged reports whether this copy came as a package, from the Microsoft
// Store.
func Packaged() bool { return inPackage() != "" }

// PretendPackaged is for tests, which run in no package: it gives back what
// undoes it. Outside a test it does nothing.
func PretendPackaged(yes bool) (undo func()) {
	if !away.yes {
		return func() {}
	}

	was := inPackage
	inPackage = func() string {
		if yes {
			return "PNScripts.Test_0"
		}

		return ""
	}

	return func() { inPackage = was }
}

// packagedConfig is the settings folder of a copy in a package.
func packagedConfig() (string, error) {
	home, err := Home()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, ".config"), nil
}

// OtherConfigDir is the settings folder of the other kind of copy: of the
// ordinary one for a copy in a package, and the other way round.
func OtherConfigDir() (string, error) {
	if Packaged() {
		return plainConfig()
	}

	return packagedConfig()
}

/*
 * GoesWithThePackage reports whether what is written to dir disappears when
 * this copy is removed: anywhere under AppData, for a copy in a package.
 */
func GoesWithThePackage(dir string) bool {
	if !Packaged() {
		return false
	}

	home, err := Home()
	if err != nil {
		return false
	}

	for _, private := range []string{filepath.Join(home, "AppData"), Env("APPDATA"), Env("LOCALAPPDATA")} {
		if private == "" {
			continue
		}

		if rel, err := filepath.Rel(strings.ToLower(private), strings.ToLower(dir)); err == nil &&
			rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}

	return false
}

// ErrGoesWithThePackage says so where a person chooses such a folder.
var ErrGoesWithThePackage = errors.New("Windows deletes that folder when the program is removed; " +
	"choose one outside AppData")

/*
 * BringSettings gives this copy the settings folder of the other kind of copy
 * when it has none of its own: somebody who had the ordinary Windows copy and
 * installs the one from the Store, or the other way round, goes on with the
 * same brain and is not asked for its recovery key. name is this program's
 * folder in the settings folder. What is there is copied, never moved, and a
 * folder that exists is never touched.
 */
func BringSettings(name string) error {
	if runtime.GOOS != "windows" && !away.yes {
		return nil
	}

	mine, err := ConfigDir()
	if err != nil {
		return err
	}

	other, err := OtherConfigDir()
	if err != nil {
		return err
	}

	from, to := filepath.Join(other, name), filepath.Join(mine, name)

	if _, err := os.Lstat(to); err == nil || !os.IsNotExist(err) {
		return nil
	}

	if info, err := os.Lstat(from); err != nil || !info.IsDir() {
		return nil
	}

	if err := os.MkdirAll(mine, 0o700); err != nil {
		return err
	}

	// Beside its place first, under a name nobody else has, so that a copy cut
	// short is not taken for one and two first starts do not mix theirs.
	half, err := os.MkdirTemp(mine, name+".half-*")
	if err != nil {
		return err
	}

	defer func() { _ = os.RemoveAll(half) }()

	if err := copyFolder(from, half); err != nil {
		return err
	}

	if err := os.Rename(half, to); err != nil {
		// Another first start was quicker: its copy is as good.
		if _, there := os.Lstat(to); there == nil {
			return nil
		}

		return err
	}

	return nil
}

// copyFolder copies plain files and folders; a link is left out.
func copyFolder(from, to string) error {
	return filepath.WalkDir(from, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}

		at := filepath.Join(to, rel)

		switch {
		case entry.IsDir():
			return os.MkdirAll(at, 0o700)
		case !entry.Type().IsRegular():
			return nil
		}

		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()

		out, err := os.OpenFile(at, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}

		if _, err := io.Copy(out, in); err != nil {
			out.Close()

			return err
		}

		return out.Close()
	})
}
