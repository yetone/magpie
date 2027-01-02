package proc

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func programs(prefix string) ([]Program, error) {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil, err
	}
	var out []Program
	for i := range all {
		p := &all[i]
		comm, _, _ := bytes.Cut(p.Proc.P_comm[:], []byte{0})
		name, pid := string(comm), int(p.Proc.P_pid)
		if !strings.HasPrefix(name, prefix) || ended(p) {
			continue
		}
		args := commandLine(pid)
		if args == "" {
			now, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
			if err == nil && (len(now) == 0 || ended(&now[0])) {
				continue // since the listing
			}
			return nil, fmt.Errorf("the command line of %s (pid %d) can't be read", name, pid)
		}
		out = append(out, Program{Kin{PID: pid, PPID: int(p.Eproc.Ppid), Args: args}, name})
	}
	return out, nil
}

// ended says a process is being taken down or waits to be collected: it
// does nothing more, and its command line is gone.
func ended(p *unix.KinfoProc) bool {
	const exiting, zombie = 0x2000, 5 // P_WEXIT and SZOMB in sys/proc.h
	return p.Proc.P_flag&exiting != 0 || p.Proc.P_stat == zombie
}
