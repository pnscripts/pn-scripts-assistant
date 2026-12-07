package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

	path = filepath.Clean(path)

	// Through a link, it is where the link points that is written.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	} else if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(dir, filepath.Base(path))
	}

	if root != "" && within(root, path) {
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

func within(root, path string) bool {
	root = filepath.Clean(root)

	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}

	rel, err := filepath.Rel(root, path)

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
}

// startsThings are folders whose files are run later, by the system, a
// session, a service manager, git, or this program.
var startsThings = []string{
	"/.config/autostart/", "/.config/systemd/", "/.config/environment.d/",
	"/.config/fish/", "/.config/pn-scripts-assistant/", "/.config/pn-brain/",
	"/.local/share/systemd/", "/.local/share/applications/", "/.git/hooks/",
	"/.ssh/", "/.gnupg/", "/library/launchagents/", "/library/launchdaemons/",
	"/start menu/programs/startup/", "/var/spool/cron/",
}

// system are the system's own folders.
var system = []string{"/etc/", "/usr/", "/bin/", "/sbin/", "/lib/", "/lib64/", "/boot/", "/opt/",
	"/var/", "/sys/", "/proc/", "/dev/", "c:/windows/", "c:/program files"}

func actsLater(path string) bool {
	p := strings.ToLower(filepath.ToSlash(path))

	if profiles[strings.ToLower(filepath.Base(path))] {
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
