package carryout

import "io/fs"

// mine is whether a folder is this person's own. On Windows the folders
// asked about lie in the person's own profile, which the system keeps.
func mine(fs.FileInfo) bool { return true }
