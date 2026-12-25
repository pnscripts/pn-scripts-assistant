// Package placewords says why a file or folder cannot be used in words a
// person understands, in the place of the system's own ("open /x/y: not a
// directory").
package placewords

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

// What is said of the reasons a person meets.
const (
	NotThere  = "there is nothing at that path"
	NoRights  = "this account may not open it"
	IsFolder  = "that is a folder, not a file"
	UnderFile = "a part of that path is a file, not a folder"
	Circle    = "that is a link that leads back to itself"
	Taken     = "something else is already at that path"
	Cannot    = "it cannot be used"
)

/*
 * Say is an error as it is told to a person. What this program said itself
 * stays; the system's part of it, with the path it repeats, becomes a
 * sentence. A reason with no sentence here is named as the system names it,
 * without the call and the path: a failing disk must not read like a wrong
 * name.
 */
func Say(err error) string {
	if err == nil {
		return ""
	}

	var (
		path *fs.PathError
		link *os.LinkError
		call *os.SyscallError
	)

	whole, raw, why := err.Error(), "", error(nil)

	switch {
	case errors.As(err, &path):
		raw, why = path.Error(), path.Err
	case errors.As(err, &link):
		raw, why = link.Error(), link.Err
	case errors.As(err, &call):
		raw, why = call.Error(), call.Err
	default:
		return whole
	}

	said := reason(why)

	switch {
	case path != nil && startsAProgram(path.Op) && !strings.Contains(strings.Replace(whole, raw, "", 1), path.Path):
		// Nobody typed this one, so without its name nothing says what is
		// missing: a program that is gone, or the folder it was to run in.
		said = path.Path + ": " + said
	case path == nil && link == nil && call.Syscall == "connect":
		// A computer that does not answer is no file.
		return whole
	}

	return strings.Replace(whole, raw, said, 1)
}

// startsAProgram is whether the system was starting a program when it failed.
func startsAProgram(call string) bool {
	return call == "fork/exec" || call == "exec" || call == "chdir"
}

func reason(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return NotThere
	case errors.Is(err, fs.ErrPermission):
		return NoRights
	case errors.Is(err, fs.ErrExist):
		return Taken
	case errors.Is(err, syscall.EISDIR):
		return IsFolder
	case errors.Is(err, syscall.ENOTDIR):
		return UnderFile
	case errors.Is(err, syscall.ELOOP):
		return Circle
	default:
		return Cannot + " (" + err.Error() + ")"
	}
}
