package artifact

import (
	"encoding/hex"
	"syscall"
	"unsafe"
)

// machineID names this computer: its hardware's own id, which a copy of
// magpie's folder on another one doesn't carry. "" when it can't be read.
func machineID() string {
	var id [16]byte
	wait := syscall.Timespec{Sec: 1}
	if _, _, e := syscall.Syscall(syscall.SYS_GETHOSTUUID, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&wait)), 0); e != 0 || id == [16]byte{} {
		return ""
	}
	return hex.EncodeToString(id[:])
}
