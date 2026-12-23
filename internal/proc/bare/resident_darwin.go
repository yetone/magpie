package bare

import (
	"errors"
	"syscall"
	"unsafe"
)

// taskInfo is libproc's struct proc_taskinfo (sys/proc_info.h).
type taskInfo struct {
	virtualSize, residentSize          uint64
	totalUser, totalSystem             uint64
	threadsUser, threadsSystem         uint64
	policy, faults, pageins, cowFaults int32
	messagesSent, messagesReceived     int32
	syscallsMach, syscallsUnix, csw    int32
	threadnum, numrunning, priority    int32
}

// proc_info's call, and its flavor, that proc_pidinfo(pid,
// PROC_PIDTASKINFO) makes.
const (
	procInfoCallPidinfo = 2
	procPidTaskInfo     = 4
)

// Resident is pid's resident memory in bytes, proc_pidinfo's
// pti_resident_size: what `ps -o rss=` says, in KiB.
func Resident(pid int) (int64, error) {
	var ti taskInfo
	n, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, procInfoCallPidinfo, uintptr(pid), procPidTaskInfo, 0, uintptr(unsafe.Pointer(&ti)), unsafe.Sizeof(ti))
	if errno != 0 {
		return 0, errno
	}
	if n != unsafe.Sizeof(ti) {
		return 0, errors.New("proc_pidinfo: a short task info")
	}
	return int64(ti.residentSize), nil
}
