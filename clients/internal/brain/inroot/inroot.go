/*
 * Package inroot makes folders inside a brain, and only while the brain is
 * at that place.
 *
 * A brain is moved, or the drive it is on is pulled out, while the program
 * runs. Until the program reopens it where it went, everything that saves
 * still holds the old place, and os.MkdirAll would make it again: an empty
 * brain folder with a skills or settings folder in it, a ghost the next
 * look around takes for a brain, and the folder a move back into that place
 * fails on (review 7.1, the soak of 14.12.2026). A writer never makes the
 * brain's own folder: the brain is opened first, and that makes it.
 */
package inroot

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pn-scripts-assistant/internal/account"
)

// ErrLeft is a folder asked for in a brain that is not at its place.
var ErrLeft = errors.New("the brain is not at this place any more")

/*
 * MkdirAll makes dir, a folder inside the brain at root, as os.MkdirAll
 * does; unless root is not a folder that is there, when it makes nothing
 * and says ErrLeft. A dir outside root is a mistake of the caller.
 */
func MkdirAll(root, dir string, perm os.FileMode) error {
	account.Guard(dir)

	root, dir = filepath.Clean(root), filepath.Clean(dir)

	if rel, err := filepath.Rel(root, dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s is not inside the brain at %s", dir, root)
	}

	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return fmt.Errorf("%w: %s", ErrLeft, root)
	}

	return os.MkdirAll(dir, perm)
}
