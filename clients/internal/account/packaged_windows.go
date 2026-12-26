package account

import (
	"syscall"
	"unsafe"
)

// withPackage asks Windows whether this process has a package's identity
// (GetCurrentPackageFullName): with one, it says how long the name is; without
// one, APPMODEL_ERROR_NO_PACKAGE.
func withPackage() bool {
	const tooShort = 122 // ERROR_INSUFFICIENT_BUFFER

	ask := syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentPackageFullName")
	if ask.Find() != nil {
		return false
	}

	var length uint32

	said, _, _ := ask.Call(uintptr(unsafe.Pointer(&length)), 0)

	return said == tooShort && length > 0
}
