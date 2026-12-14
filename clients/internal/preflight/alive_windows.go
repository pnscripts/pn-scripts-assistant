package preflight

import "golang.org/x/sys/windows"

// processAlive is whether a process with this number is running.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		// Not there, or not ours to ask about: only the second is alive.
		return err == windows.ERROR_ACCESS_DENIED
	}
	defer windows.CloseHandle(handle)

	var code uint32

	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return false
	}

	// STILL_ACTIVE
	return code == 259
}
