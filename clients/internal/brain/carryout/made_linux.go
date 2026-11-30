package carryout

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

/*
 * openMade opens a file the program left in the scratch folder, for
 * reading. The kernel is asked to walk from the scratch folder down and to
 * refuse any link on the way and any step out of it, so a link in the
 * place of the file, or of a folder above it, opens nothing. It does not
 * wait on a pipe left there either.
 */
func openMade(scratch, made string) (*os.File, error) {
	rel, err := filepath.Rel(scratch, made)
	if err != nil {
		return nil, err
	}

	dir, err := unix.Open(scratch, unix.O_PATH|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}

	defer unix.Close(dir)

	fd, err := unix.Openat2(dir, rel, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_NONBLOCK | unix.O_CLOEXEC | unix.O_NOFOLLOW,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	if err != nil {
		return nil, err
	}

	return os.NewFile(uintptr(fd), made), nil
}
