//go:build !linux

package store

// mountID: outside Linux the system is not asked which mount a file is
// on, and the brain's file is compared by itself (README, known limits).
type mountID struct{}

func mountOf(string) mountID { return mountID{} }

func (mountID) same(mountID) bool { return true }
