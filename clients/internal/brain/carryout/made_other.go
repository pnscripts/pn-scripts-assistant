//go:build !linux

package carryout

import (
	"errors"
	"os"
)

// openMade: nothing is carried out on this system yet (no program can be
// shut in here), so there is never a result to open.
func openMade(scratch, made string) (*os.File, error) {
	return nil, errors.New("no program is carried out on this system")
}
