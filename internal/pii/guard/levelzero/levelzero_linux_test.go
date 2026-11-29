//go:build linux && cgo && (amd64 || arm64)

package levelzero

import (
	"os"
	"testing"
	"unsafe"
)

func TestMissingLoaderOpensNothing(t *testing.T) {
	if openLib("libmagpie-no-such-loader.so.1") != nil {
		t.Fatal("a library that isn't there opened")
	}
}

// libc is a library dlopen finds everywhere and that has no Level Zero
// function: the probe looks each one up, finds none and reports no NPU.
func TestLoaderWithoutZeIsNoNPU(t *testing.T) {
	sym := openLib("libc.so.6")
	if sym == nil {
		t.Skip("no libc.so.6 (not glibc)")
	}
	if sym("zeInit") != 0 {
		t.Fatal("libc has zeInit")
	}
	var d driverState
	probe(&d, sym)
	if d.found || d.err != nil {
		t.Fatalf("found %v, err %v; want no NPU and no error", d.found, d.err)
	}
}

// zeCall reaches a C function through the trampoline with an integer and a
// pointer argument and reads its 32-bit result.
func TestZeCallReachesC(t *testing.T) {
	sym := openLib("libc.so.6")
	if sym == nil {
		t.Skip("no libc.so.6 (not glibc)")
	}
	getpid, strlen, abs := sym("getpid"), sym("strlen"), sym("abs")
	if getpid == 0 || strlen == 0 || abs == 0 {
		t.Fatal("libc lacks getpid, strlen or abs")
	}
	if got := zeCall(getpid); int(got) != os.Getpid() {
		t.Errorf("getpid: %d, want %d", got, os.Getpid())
	}
	s := []byte("level zero\x00")
	if got := zeCall(strlen, uintptr(unsafe.Pointer(&s[0]))); got != 10 {
		t.Errorf("strlen: %d, want 10", got)
	}
	// abs takes an int: the callee reads only the low 32 bits of the register.
	if got := int32(zeCall(abs, uintptr(0xdeadbeef_fffffff9))); got != 7 {
		t.Errorf("abs(-7): %d, want 7", got)
	}
}
