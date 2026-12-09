package provider

import (
	"hash/maphash"
	"os"
	"syscall"
	"unsafe"
)

// environSum hashes Windows' environment block where the system keeps
// it, the variables syscall.Environ reads, without a string made of each:
// os.Environ decoded every variable from UTF-16 on each StampNow, some 60
// allocations a stamp (TestEnvironSumAllocatesNothing).
func environSum() uint64 {
	var h maphash.Hash
	h.SetSeed(environSeed)
	envp, err := syscall.GetEnvironmentStrings()
	if err != nil || envp == nil {
		for _, kv := range os.Environ() {
			h.WriteString(kv)
			h.WriteByte(0)
		}
		return h.Sum64()
	}
	defer syscall.FreeEnvironmentStrings(envp)
	// NUL-ended variables, the block ended by an empty one
	const size = unsafe.Sizeof(*envp)
	end := unsafe.Pointer(envp)
	for *(*uint16)(end) != 0 {
		for *(*uint16)(end) != 0 {
			end = unsafe.Add(end, size)
		}
		end = unsafe.Add(end, size)
	}
	h.Write(unsafe.Slice((*byte)(unsafe.Pointer(envp)), uintptr(end)-uintptr(unsafe.Pointer(envp))))
	return h.Sum64()
}
