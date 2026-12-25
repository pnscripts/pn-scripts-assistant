package placewords

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestAReasonOfTheSystemsIsSaidInWords(t *testing.T) {
	// Windows has one number for a missing folder on the way and for a file
	// in the place of one, so there it is said as what is not there.
	underFile := UnderFile
	if runtime.GOOS == "windows" {
		underFile = NotThere
	}

	at := func(err error) error { return &fs.PathError{Op: "open", Path: "/a/b", Err: err} }

	for _, c := range []struct {
		err  error
		want string
	}{
		{at(syscall.ENOENT), NotThere},
		{at(syscall.EACCES), NoRights},
		{at(syscall.EEXIST), Taken},
		{at(syscall.EISDIR), IsFolder},
		{at(syscall.ENOTDIR), underFile},
		{at(syscall.ELOOP), Circle},
		{at(errors.New("input/output error")), "it cannot be used (input/output error)"},
		{fmt.Errorf("cannot open /a/b: %w", at(syscall.EACCES)), "cannot open /a/b: " + NoRights},
		{&os.LinkError{Op: "rename", Old: "/a", New: "/b", Err: syscall.EACCES}, NoRights},
		{os.NewSyscallError("write", syscall.EACCES), NoRights},
		{errors.New("the sheet is empty"), "the sheet is empty"},
		{nil, ""},
	} {
		if got := Say(c.err); got != c.want {
			t.Errorf("Say(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

// On every system, a real one: nothing there is said the same way.
func TestAMissingFileIsSaidInWords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "none", "x.txt")

	_, err := os.ReadFile(path)
	if got := Say(err); got != NotThere {
		t.Errorf("%v is said as %q", err, got)
	}
}

/*
 * A program that is gone, and the folder it was to run in, were named by
 * nobody, so the message names them. A computer that does not answer is not
 * "a file that cannot be used" (review of 2.0.4, pass 11, finding 9).
 */
func TestTheOnlyNameOfWhatIsMissingIsKept(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")

	if got, want := Say(exec.Command(gone).Run()), gone+": "+NotThere; got != want {
		t.Errorf("a program that is gone is said as %q, want %q", got, want)
	}

	here, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	inside := exec.Command(here, "-test.run=^$")
	inside.Dir = gone

	err = inside.Run()
	if got := Say(err); !strings.Contains(got, gone) || strings.Contains(got, "chdir") {
		t.Errorf("%v is said as %q", err, got)
	}

	missing := &fs.PathError{Op: "fork/exec", Path: "/usr/bin/x", Err: syscall.ENOENT}
	if got, want := Say(fmt.Errorf("/usr/bin/x did not start: %w", missing)), "/usr/bin/x did not start: "+NotThere; got != want {
		t.Errorf("the name is said twice: %q, want %q", got, want)
	}

	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	if got := Say(refused); got != refused.Error() {
		t.Errorf("a computer that does not answer is said as %q", got)
	}
}
