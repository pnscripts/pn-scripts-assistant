package preflight

import (
	"errors"
	"syscall"
	"unsafe"
)

// memoryStatusEx is MEMORYSTATUSEX of the Windows API, field for field.
type memoryStatusEx struct {
	length               uint32
	memoryLoad           uint32
	totalPhys            uint64
	availPhys            uint64
	totalPageFile        uint64
	availPageFile        uint64
	totalVirtual         uint64
	availVirtual         uint64
	availExtendedVirtual uint64
}

// totalMemory is the physical memory Windows reports, in bytes: ullTotalPhys
// of GlobalMemoryStatusEx, the number Task Manager counts from. Until 2.0.2
// nothing read it, and setup chose models as if the computer had none.
func totalMemory() (uint64, error) {
	status := memoryStatusEx{}
	status.length = uint32(unsafe.Sizeof(status))

	// kernel32 is in every Windows process already, so naming it loads
	// nothing from a folder somebody could write to.
	call := syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
	if err := call.Find(); err != nil {
		return 0, err
	}

	ok, _, err := call.Call(uintptr(unsafe.Pointer(&status)))
	if ok == 0 {
		return 0, err
	}

	if status.totalPhys == 0 {
		return 0, errors.New("Windows reports no physical memory")
	}

	return status.totalPhys, nil
}
