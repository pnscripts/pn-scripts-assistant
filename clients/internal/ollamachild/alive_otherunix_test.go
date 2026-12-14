//go:build unix && !linux

package ollamachild

func zombie(int) bool { return false }
