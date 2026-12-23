package proc

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

func appMemory(root int) ([]Held, error) {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	kin := make([]Kin, 0, len(all))
	comm := make(map[int]string, len(all))
	for _, p := range all {
		pid := int(p.Proc.P_pid)
		kin = append(kin, Kin{PID: pid, PPID: int(p.Eproc.Ppid)})
		comm[pid] = string(bytes.TrimRight(p.Proc.P_comm[:], "\x00"))
	}
	if _, ok := comm[root]; !ok {
		return nil, errors.New("no such process")
	}
	pids := append([]int{root}, under(kin, root)...)
	in := make(map[int]bool, len(pids))
	for _, p := range pids {
		in[p] = true
	}
	// what launchd started for root (WebKit's processes, a helper left
	// when its parent ended): only this user's, asked one by one
	uid := uint32(os.Getuid())
	for _, p := range all {
		pid := int(p.Proc.P_pid)
		if in[pid] || p.Eproc.Ppid != 1 || p.Eproc.Ucred.Uid != uid || Responsible(pid) != root {
			continue
		}
		for _, q := range append([]int{pid}, under(kin, pid)...) {
			if !in[q] {
				in[q] = true
				pids = append(pids, q)
			}
		}
	}
	parent := make(map[int]int, len(kin))
	for _, k := range kin {
		parent[k.PID] = k.PPID
	}
	rows := make([]Held, 0, len(pids))
	for _, pid := range pids {
		n, err := footprint(pid)
		if err != nil {
			if pid == root {
				return nil, err
			}
			continue // ended since the listing
		}
		name := exeName(pid)
		if name == "" {
			name = comm[pid]
		}
		rows = append(rows, Held{PID: pid, PPID: parent[pid], Name: name, Bytes: n})
	}
	return rows, nil
}

// rusageInfoV0 is libproc's struct rusage_info_v0 (sys/resource.h).
type rusageInfoV0 struct {
	uuid                                         [16]byte
	userTime, systemTime, idleWakeups, intrWakes uint64
	pageins, wiredSize, residentSize             uint64
	physFootprint, procStart, procExit           uint64
}

// proc_info's calls and flavors that proc_pid_rusage(pid, RUSAGE_INFO_V0)
// and proc_pidpath make.
const (
	procInfoCallPidinfo   = 2
	procInfoCallPidRusage = 9
	rusageInfoV0Flavor    = 0
	procPidPathInfo       = 11
)

// footprint is pid's phys_footprint, what Activity Monitor and
// footprint(1) say it holds: its resident size leaves out what is
// compressed or swapped, and a web content process's was 45MB beside a
// footprint of 684MB.
func footprint(pid int) (int64, error) {
	var ri rusageInfoV0
	_, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, procInfoCallPidRusage, uintptr(pid), rusageInfoV0Flavor, 0, uintptr(unsafe.Pointer(&ri)), 0)
	if errno != 0 {
		return 0, errno
	}
	return int64(ri.physFootprint), nil
}

// exeName is the file name of pid's executable, proc_pidpath's; "" when
// it can't be read. The process table's name is cut at 16 bytes.
func exeName(pid int) string {
	var buf [4 * 1024]byte // PROC_PIDPATHINFO_MAXSIZE
	_, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, procInfoCallPidinfo, uintptr(pid), procPidPathInfo, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if errno != 0 {
		return ""
	}
	if i := bytes.IndexByte(buf[:], 0); i > 0 {
		return filepath.Base(string(buf[:i]))
	}
	return ""
}
