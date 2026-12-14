//go:build linux

package store

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

/*
 * A drive cloned from the brain's own drive (a spare stick written from it
 * byte for byte) carries the same file numbers, and once the first drive is
 * out the second may well be given the same device number. The file at the
 * brain's place then has the same device and the same inode as the one open,
 * and is another file. What tells them apart is the mount: every mounting of
 * a drive is a new mount, even of the same drive.
 *
 * A bind mount of the brain's folder over itself is exactly that, the same
 * device and the same inodes under a new mount, and needs no root inside a
 * user namespace of its own. The test runs itself again in one.
 */
func TestAFileUnderAnotherMountIsReplaced(t *testing.T) {
	if os.Getenv("PN_STORE_IN_NAMESPACE") == "1" {
		aFileUnderAnotherMount(t)

		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestAFileUnderAnotherMountIsReplaced$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "PN_STORE_IN_NAMESPACE=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
	}

	out, err := cmd.CombinedOutput()
	if err != nil && cmd.ProcessState == nil {
		// The namespace could not be made at all (a system that allows
		// no user namespaces): nothing here can mount, so nothing to test.
		t.Skipf("no user namespace on this system: %v", err)
	}

	t.Logf("%s", out)

	// The namespace was made but may not mount (Ubuntu 23.10 and later
	// with kernel.apparmor_restrict_unprivileged_userns=1): said by the
	// run inside, and nothing could be tested.
	if err == nil && strings.Contains(string(out), "--- SKIP") {
		t.Skip("this system allows no mounts in a user namespace")
	}

	if err != nil {
		t.Fatalf("the run in its own namespace failed: %v", err)
	}
}

func aFileUnderAnotherMount(t *testing.T) {
	// Mounts made here stay here.
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		// EPERM, or EACCES where AppArmor restricts user namespaces
		// (the CI's Ubuntu runners): no mount can be made here at all.
		if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
			t.Skipf("no mounts in this user namespace: %v", err)
		}

		t.Fatalf("making the mounts private: %v", err)
	}

	stick := filepath.Join(t.TempDir(), "STICK")
	if err := os.MkdirAll(stick, 0o700); err != nil {
		t.Fatal(err)
	}

	db, err := Open(filepath.Join(stick, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if db.Replaced() {
		t.Fatal("a brain just opened counts as replaced")
	}

	if err := unix.Mount(stick, stick, "", unix.MS_BIND, ""); err != nil {
		t.Fatalf("mounting the folder again: %v", err)
	}
	defer unix.Unmount(stick, unix.MNT_DETACH)

	if !db.Replaced() {
		t.Fatal("the same device and inode under another mount was taken for the file open")
	}

	if err := db.Reopen(); err != nil {
		t.Fatal(err)
	}

	if db.Replaced() {
		t.Fatal("opened again under the new mount, and still counted as replaced")
	}
}
