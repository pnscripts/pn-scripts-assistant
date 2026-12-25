package placewords

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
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
