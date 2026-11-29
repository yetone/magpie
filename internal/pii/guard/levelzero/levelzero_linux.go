//go:build linux && cgo && (amd64 || arm64)

package levelzero

// Level Zero isn't linked at build time: libze_loader.so.1 is opened when
// the NPU is first asked for, so a computer without it starts as before
// and reads on the CPU. glibc before 2.34 keeps dlopen in libdl.

/*
#cgo LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>

static uintptr_t ze_open(const char *name) {
	return (uintptr_t)dlopen(name, RTLD_NOW | RTLD_LOCAL);
}

static uintptr_t ze_sym(uintptr_t lib, const char *name) {
	return (uintptr_t)dlsym((void *)lib, name);
}

// Every Level Zero function magpie calls takes at most six arguments, each
// a pointer, a handle or an integer, and returns a 32-bit ze_result_t. On
// x86-64 (System V) and arm64 (AAPCS64) all six go in registers, and a
// callee taking fewer, or a uint32_t, reads only the registers and bits it
// declares, so one six-argument trampoline calls them all.
typedef uint32_t (*ze_fn)(uintptr_t, uintptr_t, uintptr_t, uintptr_t, uintptr_t, uintptr_t);

static uint32_t ze_call(uintptr_t fn, uintptr_t a0, uintptr_t a1, uintptr_t a2,
		uintptr_t a3, uintptr_t a4, uintptr_t a5) {
	return ((ze_fn)fn)(a0, a1, a2, a3, a4, a5);
}
*/
import "C"

import "unsafe"

// loaderName is the Level Zero loader's soname, from Intel's level-zero
// package (and linux-npu-driver's install), as ze_loader.dll on Windows.
const loaderName = "libze_loader.so.1"

// openLoader opens the system's Level Zero loader and finds its functions
// by name, or is nil when there is none.
func openLoader() func(string) uintptr { return openLib(loaderName) }

func openLib(name string) func(string) uintptr {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	lib := C.ze_open(cname)
	if lib == 0 {
		return nil // not installed, or a library it needs is missing
	}
	return func(sym string) uintptr {
		cs := C.CString(sym)
		defer C.free(unsafe.Pointer(cs))
		return uintptr(C.ze_sym(lib, cs))
	}
}

// cCall calls fn through the C trampoline; zeCall (zecall_linux.go) keeps
// the arguments' memory alive around it.
func cCall(fn uintptr, a *[6]uintptr) uint32 {
	return uint32(C.ze_call(C.uintptr_t(fn), C.uintptr_t(a[0]), C.uintptr_t(a[1]), C.uintptr_t(a[2]),
		C.uintptr_t(a[3]), C.uintptr_t(a[4]), C.uintptr_t(a[5])))
}
