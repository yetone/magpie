package proc

import (
	"bytes"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

func exePaths() ([]string, error) {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(all))
	for i := range all {
		p, err := exePath(int(all[i].Proc.P_pid))
		if err == syscall.EPERM {
			return nil, err
		}
		if p != "" { // the kernel, or one that has ended since, runs no file
			out = append(out, p)
		}
	}
	return out, nil
}

// exePath is the file pid runs, proc_pidpath's: where it lies now, not
// the path it was started at.
func exePath(pid int) (string, error) {
	var buf [4 * 1024]byte // PROC_PIDPATHINFO_MAXSIZE
	_, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, procInfoCallPidinfo, uintptr(pid), procPidPathInfo, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if errno != 0 {
		return "", errno
	}
	path, _, _ := bytes.Cut(buf[:], []byte{0})
	return string(path), nil
}
