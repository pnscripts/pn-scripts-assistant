//go:build !linux && !windows && !darwin

package pro

// machineID is not known on this system: a random id is kept instead.
func machineID() string { return "" }
