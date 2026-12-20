//go:build !unix && !windows

package seat

// folderID is empty where a folder's identity cannot be read: a folder
// that came back at another place is then never followed (movedTo).
func folderID(string) string { return "" }
