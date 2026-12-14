//go:build !linux && !windows

package deviceid

// Of says nothing outside Linux and Windows: the brain's storage is then
// known by the brain's own numbers and its write generation only
// (README, known limits).
func Of(string) ID { return ID{} }
