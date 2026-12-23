package proc

import (
	"errors"

	"github.com/yetone/magpie/internal/proc/bare"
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
		held, err := bare.Resident(pid)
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
