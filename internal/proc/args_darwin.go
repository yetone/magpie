package proc

import (
	"bytes"
	"encoding/binary"

	"golang.org/x/sys/unix"
)

// commandLine is a process's command line as ps prints it, its arguments
// apart by a space; "" when it can't be read.
func commandLine(pid int) string {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return ""
	}
	return procArgs(b)
}

// procArgs reads kern.procargs2: the argument count, the path the process
// was started from, NULs to fill up, then the arguments and after them the
// environment, each ended by a NUL.
func procArgs(b []byte) string {
	if len(b) < 4 {
		return ""
	}
	n := int(binary.NativeEndian.Uint32(b))
	_, rest, _ := bytes.Cut(b[4:], []byte{0})
	args := bytes.Split(bytes.TrimLeft(rest, "\x00"), []byte{0})
	return string(bytes.Join(args[:min(max(n, 0), len(args))], []byte(" ")))
}
