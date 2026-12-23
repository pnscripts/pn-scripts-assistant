package sysmem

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

// read is the physical memory Windows reports: ullTotalPhys and
// ullAvailPhys of GlobalMemoryStatusEx, the numbers Task Manager counts
// from. Until 2.0.2 nothing read them, and both setup and the running
// program chose models as if the computer had no memory.
func read() (total, available uint64, err error) {
	status := memoryStatusEx{}
	status.length = uint32(unsafe.Sizeof(status))

	// kernel32 is in every Windows process already, so naming it loads
	// nothing from a folder somebody could write to.
	call := syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
	if err := call.Find(); err != nil {
		return 0, 0, err
	}

	ok, _, failed := call.Call(uintptr(unsafe.Pointer(&status)))
	if ok == 0 {
		return 0, 0, failed
	}

	if status.totalPhys == 0 {
		return 0, 0, errors.New("Windows reports no physical memory")
	}

	return status.totalPhys, status.availPhys, nil
}
