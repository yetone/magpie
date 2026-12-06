//go:build windows && (amd64 || arm64)

package levelzero

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// openLoader loads System32's ze_loader.dll and finds its functions by
// name, or is nil when Windows has none.
func openLoader() func(string) uintptr {
	dll := windows.NewLazySystemDLL("ze_loader.dll")
	if err := dll.Load(); err != nil {
		return nil // no Level Zero runtime on this computer
	}
	return func(name string) uintptr {
		p := dll.NewProc(name)
		if p.Find() != nil {
			return 0
		}
		return p.Addr()
	}
}

// zeCall calls the Level Zero function at fn and returns its ze_result_t.
// Every argument is an integer or a pointer, so it goes in a register
// either way (ZE_APICALL is __cdecl, which x64 and arm64 Windows ignore).
// A pointer converted to uintptr in the call is kept alive and on the
// heap until it returns, as with syscall.SyscallN.
//
//go:uintptrescapes
func zeCall(fn uintptr, a ...uintptr) uint32 {
	r, _, _ := syscall.SyscallN(fn, a...)
	return uint32(r)
}
