//go:build !unix

package office

// noFollow is nothing where an open has no such flag (Windows): every
// part of a path is looked at with Lstat before it is opened (inside).
const noFollow = 0

func isLinkError(error) bool { return false }
