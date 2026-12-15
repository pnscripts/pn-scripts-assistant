package finder

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

/*
 * Soak 12h-2, 15.12.2026: a person moved the brain off a stick to the
 * home folder the way a person does it across drives (copied, then the
 * original deleted), the stick still plugged in. The stick was then
 * empty, and an empty drive's folder was taken for the mount point an
 * unplugged drive leaves behind: the program said the drive was gone,
 * did not follow the brain, and every start after it waited for a drive
 * that was plugged in the whole time ("That place is not available
 * right now").
 */

// mountedAs says which drive folders have a storage mounted at them, for
// one test (the drives here are plain folders).
func mountedAs(t *testing.T, mounted func(dir string) bool) {
	t.Helper()

	was := MountedAt
	MountedAt = mounted

	t.Cleanup(func() { MountedAt = was })
}

// copyAcross copies a brain's folder as a person does across drives.
func copyAcross(t *testing.T, from, to string) {
	t.Helper()

	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)

		if d.IsDir() {
			return os.MkdirAll(dst, 0o700)
		}

		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}

		return os.WriteFile(dst, raw, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAnEmptyDrivePluggedInIsNotAway(t *testing.T) {
	base := t.TempDir()
	t.Setenv("PN_SCRIPTS_ASSISTANT_DRIVES", base)

	drive := filepath.Join(base, "STICK")
	if err := os.MkdirAll(drive, 0o700); err != nil {
		t.Fatal(err)
	}

	plugged := true
	mountedAs(t, func(dir string) bool { return plugged && filepath.Clean(dir) == drive })

	if OnADriveThatIsAway(filepath.Join(drive, "Brain")) {
		t.Error("an empty drive that is plugged in is taken for one that is away")
	}

	// Unplugged, its mount point left behind, empty: away.
	plugged = false
	if !OnADriveThatIsAway(filepath.Join(drive, "Brain")) {
		t.Error("the empty folder an unplugged drive left is not away")
	}

	// And the folder gone with it: away.
	os.Remove(drive)
	plugged = true
	if !OnADriveThatIsAway(filepath.Join(drive, "Brain")) {
		t.Error("a drive whose folder is gone is not away")
	}
}

// At start: the note names the brain's old place on the stick, now
// empty and plugged in; the same brain is in the home folder.
func TestAtStartABrainCopiedOffAPluggedInDriveIsOpenedWhereItWent(t *testing.T) {
	keptHere(t)

	base := t.TempDir()
	t.Setenv("PN_SCRIPTS_ASSISTANT_DRIVES", base)

	drive := filepath.Join(base, "STICK")
	os.MkdirAll(drive, 0o700)
	mountedAs(t, func(dir string) bool { return filepath.Clean(dir) == drive })

	was := filepath.Join(drive, "Brain")
	now := "/home/you/Brains/Brain"
	at := time.Date(2026, 12, 15, 3, 47, 0, 0, time.UTC)

	d := Decide(Situation{
		Pointer: &Pointer{Path: was, ID: "1"},
		Found:   []Brain{{Path: now, ID: "1", Facts: 30, LastChange: at, Content: "c1"}},
	})

	want := Decision{Open: now, ID: "1", Why: "the same brain, moved", MovedFrom: was, Repoint: true}
	if d.Open != want.Open || d.Why != want.Why || d.MovedFrom != want.MovedFrom || d.Away != "" || len(d.Ask) != 0 {
		t.Errorf("got %+v, want %+v", d, want)
	}

	// The same with the stick out (its mount point left behind): the copy
	// is never opened by itself, and never waited for in silence: asked.
	mountedAs(t, func(string) bool { return false })

	if d := Decide(Situation{
		Pointer: &Pointer{Path: was, ID: "1"},
		Found:   []Brain{{Path: now, ID: "1", Facts: 30, LastChange: at, Content: "c1"}},
	}); d.Open != "" || d.Why != WhyDriveAwayCopyElsewhere || len(d.Ask) != 1 {
		t.Errorf("the stick out: %+v, want asked", d)
	}
}

// While running: copied to the home folder and deleted from the stick,
// the stick still in: followed to the home folder.
func TestWhileRunningABrainCopiedOffAPluggedInDriveIsFollowed(t *testing.T) {
	keptHere(t)

	home := t.TempDir()
	accountAt(t, home)
	t.Setenv("PN_SCRIPTS_ASSISTANT_SEARCH_PATHS", "")

	base := t.TempDir()
	t.Setenv("PN_SCRIPTS_ASSISTANT_DRIVES", base)

	drive := filepath.Join(base, "STICK")
	mountedAs(t, func(dir string) bool { return filepath.Clean(dir) == drive })

	open := filepath.Join(drive, "Brain")
	brainAt(t, open, "55", []string{"a"}, nil)

	var told [][2]string

	w := &Watch{
		Open:    func() (string, string) { return open, "55" },
		Changes: Changes{BrainGone: func(a, b string) { told = append(told, [2]string{a, b}) }},
	}
	w.Refresh(context.Background())

	now := filepath.Join(home, "Brains", "Brain")
	copyAcross(t, open, now)
	os.RemoveAll(open)

	w.Refresh(context.Background())

	if len(told) != 1 || told[0] != [2]string{open, now} {
		t.Errorf("told %v, want the brain followed to %s", told, now)
	}
}

/*
 * The same with a real mount (Linux, a user namespace of its own, no
 * root): the test runs itself again inside it, mounts a tmpfs as the
 * stick and asks whether the stick, empty, is away.
 */
func TestAnEmptyStickMountedForRealIsNotAway(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("mounts are made this way on Linux only")
	}

	if os.Getenv("FINDER_IN_NAMESPACE") == "1" {
		inTheNamespace(t)

		return
	}

	unshare, err := exec.LookPath("unshare")
	if err != nil {
		t.Skip("no unshare here")
	}

	base := t.TempDir()

	cmd := exec.Command(unshare, "-Urm", "--propagation", "private", os.Args[0],
		"-test.run=^TestAnEmptyStickMountedForRealIsNotAway$", "-test.v")
	cmd.Env = append(os.Environ(), "FINDER_IN_NAMESPACE=1", "FINDER_DRIVES="+base)

	out, err := cmd.CombinedOutput()
	if err != nil {
		if probe := exec.Command(unshare, "-Urm", "true"); probe.Run() != nil {
			t.Skipf("user namespaces are not allowed here: %s", out)
		}

		t.Fatalf("in the namespace: %v\n%s", err, out)
	}

	t.Logf("%s", out)
}

func inTheNamespace(t *testing.T) {
	base := os.Getenv("FINDER_DRIVES")
	t.Setenv("PN_SCRIPTS_ASSISTANT_DRIVES", base)

	stick := filepath.Join(base, "STICK")
	if err := os.MkdirAll(stick, 0o700); err != nil {
		t.Fatal(err)
	}

	// Unmounted, the folder is what an unplugged drive leaves behind.
	if !OnADriveThatIsAway(filepath.Join(stick, "Brain")) {
		t.Fatal("the empty mount point of an unplugged drive is not away")
	}

	if out, err := exec.Command("mount", "-t", "tmpfs", "-o", "size=1m", "teststick", stick).CombinedOutput(); err != nil {
		t.Fatalf("mount: %v %s", err, out)
	}

	defer exec.Command("umount", "-l", stick).Run()

	if OnADriveThatIsAway(filepath.Join(stick, "Brain")) {
		t.Fatal("an empty stick that is plugged in is taken for one that is away")
	}
}
