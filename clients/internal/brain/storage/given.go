package storage

import (
	"os"
	"path/filepath"

	"pn-scripts-assistant/internal/account"
)

/*
 * TestDrivesEnv names, in a test, the folders that stand for the drives of
 * the computer (a list, separated as PATH is).
 *
 * Listing the drives is not only reading. Whether each can be written is
 * found out by writing a small file at its top and removing it, and setup
 * goes on to make and remove the folder a brain would use there. From a
 * test that happened on every drive plugged into the computer the tests
 * ran on, the owner's among them. So a test binary is shown no drive of
 * the computer: only the folders the test itself names here.
 */
const TestDrivesEnv = "PN_SCRIPTS_ASSISTANT_TEST_DRIVES"

// mountsToOffer is what the system has mounted, or in a test what the test
// gave.
func mountsToOffer() ([]mount, error) {
	if _, test := account.InATest(); !test {
		return mountPoints()
	}

	var out []mount

	for _, path := range filepath.SplitList(os.Getenv(TestDrivesEnv)) {
		if path != "" {
			out = append(out, mount{Path: path, Type: "test"})
		}
	}

	return out, nil
}
