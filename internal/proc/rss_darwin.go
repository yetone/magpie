package proc

import (
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// osResidents lists root and every process under it, each with its parent
// and resident memory, asking the kernel and no other program: the
// processes and their parents from one kern.proc.all sysctl, then each of
// the tree's resident size by proc_pidinfo, as ps reads it. `ps -A` asked
// that of every process on the machine, and on a Mac with a stale NFS
// mount it hung in the kernel past its kill (mayne_wong on X).
func osResidents(root int) ([]resident, error) {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	kin := make([]Kin, 0, len(all))
	parent := make(map[int]int, len(all))
	for _, p := range all {
		pid, ppid := int(p.Proc.P_pid), int(p.Eproc.Ppid)
		kin = append(kin, Kin{PID: pid, PPID: ppid})
		parent[pid] = ppid
	}
	if _, ok := parent[root]; !ok {
		return nil, errors.New("no such process")
	}
	var rows []resident
	for _, pid := range append([]int{root}, under(kin, root)...) {
		held, err := taskResident(pid)
		if err != nil {
			if pid == root {
				return nil, err
			}
			continue // ended since the listing
		}
		rows = append(rows, resident{pid, parent[pid], held})
	}
	return rows, nil
}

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

// taskResident is pid's resident memory in bytes, proc_pidinfo's
// pti_resident_size: what `ps -o rss=` says, in KiB.
func taskResident(pid int) (int64, error) {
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
