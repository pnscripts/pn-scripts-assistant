package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"runtime"
	"strings"

	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/protect"
)

/*
 * PutBackFreely is whether a call may run without asking under „Само за
 * важното“ (permits.OnlyWhatMatters, ADR 0009): a file this program writes
 * or edits, whose previous version can be kept first (TakenBack says yes),
 * and only where a file is just a file.
 *
 * Not where writing a file is acting later or acting on the assistant
 * itself: the brain's own folder (its settings, its standing yes answers,
 * its protections), the program's settings folder, shell profiles, programs
 * started at login, services, git hooks and the system's own folders. A
 * write there is a command run later, or permission given to itself, and
 * that is asked. Nor a file whose previous version cannot be read (it could
 * not be kept) or is too big to keep a copy of. Found by the review of this
 * change.
 *
 * root is the brain's folder. Anything this cannot judge is asked.
 */
func PutBackFreely(t Tool, args json.RawMessage, root string) bool {
	if t == nil || TakenBack(t, args) != Undone {
		return false
	}

	path := KeptFile(t, args)
	if path == "" || !filepath.IsAbs(path) {
		return false
	}

	named := filepath.Clean(path)
	path = resolved(named)

	// A link to what is not there: taking the file back would leave the link.
	if _, err := os.Lstat(named); err == nil {
		if _, err := os.Lstat(path); err != nil {
			return false
		}
	}

	for _, own := range []string{root, paths.MachineFolder(), paths.LegacyHomeRoot()} {
		if own != "" && within(own, path) {
			return false
		}
	}

	// The program itself.
	if self, err := os.Executable(); err == nil && samePath(resolved(self), path) {
		return false
	}

	if actsLater(path) {
		return false
	}

	info, err := os.Lstat(path)

	switch {
	case os.IsNotExist(err):
		// A new file: putting it back is removing it.
		return true
	case err != nil:
		return false
	case !info.Mode().IsRegular():
		return false
	case info.Size() > KeptAtMost:
		return false
	}

	f, err := os.Open(path)
	if err != nil {
		return false
	}

	f.Close()

	return true
}

// KeptAtMost is the largest earlier version written over without asking:
// a copy of it is kept for undo, and a copy of anything bigger is a lot to
// keep for a write nobody was asked about.
const KeptAtMost = 20 << 20

/*
 * resolved is where a write to path lands: through a link anywhere on the
 * way, including folders the write will make (write_file makes missing
 * folders, so a link above them still decides where it goes), and through a
 * junction of Windows, which filepath.EvalSymlinks leaves as it is: a write
 * through one into the Startup folder was judged by its name (review 3 of
 * 2.0.5). The one walk protected places are found by.
 */
func resolved(path string) string {
	if at := protect.Leads(path); at != "" {
		return at
	}

	return path
}

// folded is a path as the file system compares it: without case where the
// usual file systems ignore it (Windows, macOS).
func folded(p string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(p)
	}

	return p
}

func samePath(a, b string) bool { return folded(filepath.Clean(a)) == folded(filepath.Clean(b)) }

func within(root, path string) bool {
	root = resolved(filepath.Clean(root))

	rel, err := filepath.Rel(folded(root), folded(path))

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// profiles are files a shell or a desktop session runs when it starts.
var profiles = map[string]bool{
	".bashrc": true, ".bash_profile": true, ".bash_login": true, ".bash_logout": true,
	".profile": true, ".zshrc": true, ".zprofile": true, ".zshenv": true, ".zlogin": true,
	".zlogout": true, ".kshrc": true, ".cshrc": true, ".tcshrc": true, ".xprofile": true,
	".xinitrc": true, ".xsession": true, ".xsessionrc": true, ".pam_environment": true,
	".inputrc": true, "config.fish": true, "crontab": true,
	"microsoft.powershell_profile.ps1": true, "profile.ps1": true,
	// Run later by git, an editor or every Python start (review pass 2).
	".gitconfig": true, ".vimrc": true, ".exrc": true, "sitecustomize.py": true,
	"usercustomize.py": true,
}

// runEndings are files that run when they are opened or a program starts:
// a desktop launcher, a Python path file.
var runEndings = []string{".desktop", ".pth"}

// startsThings are folders whose files are run later, by the system, a
// session, a service manager, git, or this program.
var startsThings = []string{
	"/.config/autostart/", "/.config/systemd/", "/.config/environment.d/",
	"/.config/fish/", "/.config/pn-scripts-assistant/", "/.config/pn-brain/",
	"/.local/share/systemd/", "/.local/share/applications/", "/.git/hooks/",
	// Programs on PATH: a new file there stands in for a command.
	"/.local/bin/", "/.config/nvim/", "/.vim/",
	"/.ssh/", "/.gnupg/", "/library/launchagents/", "/library/launchdaemons/",
	"/start menu/programs/startup/", "/var/spool/cron/",
}

// system are the system's own folders.
var system = []string{"/etc/", "/usr/", "/bin/", "/sbin/", "/lib/", "/lib64/", "/boot/", "/opt/",
	"/var/", "/sys/", "/proc/", "/dev/", "c:/windows/", "c:/program files"}

func actsLater(path string) bool {
	p := strings.ToLower(filepath.ToSlash(path))

	base := strings.ToLower(filepath.Base(path))

	if profiles[base] {
		return true
	}

	for _, e := range runEndings {
		if strings.HasSuffix(base, e) {
			return true
		}
	}

	// ~/bin, on PATH on most systems.
	if home, err := account.Home(); err == nil && within(filepath.Join(home, "bin"), path) {
		return true
	}

	for _, s := range startsThings {
		if strings.Contains(p+"/", s) {
			return true
		}
	}

	for _, s := range system {
		if strings.HasPrefix(p+"/", s) {
			return true
		}
	}

	return false
}
