package tuidrive

import (
	"bytes"
	"encoding/binary"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc/bare"
	"golang.org/x/sys/unix"
)

// processes lists every process from one kern.proc.all sysctl.
func processes() ([]process, error) {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	now := time.Now()
	ps := make([]process, 0, len(all))
	for i := range all {
		p := &all[i]
		ps = append(ps, process{
			pid:  int(p.Proc.P_pid),
			ppid: int(p.Eproc.Ppid),
			age:  now.Sub(time.Unix(p.Proc.P_starttime.Unix())),
			name: unix.ByteSliceToString(p.Proc.P_comm[:]),
		})
	}
	return ps, nil
}

func residentKiB(pid int) (int64, error) {
	b, err := bare.Resident(pid)
	return b >> 10, err
}

// arguments is pid's command line, its arguments joined with spaces as ps
// joins them, "" when the kernel doesn't tell it.
func arguments(pid int) string {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return ""
	}
	return argumentsIn(b)
}

// argumentsIn reads kern.procargs2's answer: how many arguments there are,
// the path of the program, NULs up to a word's end, then each argument
// ended by a NUL, and the environment, which is left alone.
func argumentsIn(b []byte) string {
	if len(b) < 4 {
		return ""
	}
	n := int(binary.NativeEndian.Uint32(b))
	_, b, _ = bytes.Cut(b[4:], []byte{0})
	b = bytes.TrimLeft(b, "\x00")
	var args []string
	for len(args) < n && len(b) > 0 {
		var a []byte
		a, b, _ = bytes.Cut(b, []byte{0})
		args = append(args, string(a))
	}
	return strings.Join(args, " ")
}
