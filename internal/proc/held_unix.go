//go:build !windows && !darwin

package proc

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// appMemory reads the resident memory of root and of every process under
// it (WebKitGTK's web process is one), each named by its /proc comm.
func appMemory(root int) ([]Held, error) {
	rows, err := osResidents(root)
	if err != nil {
		return nil, err
	}
	held := make(map[int]resident, len(rows))
	kin := make([]Kin, 0, len(rows))
	for _, r := range rows {
		held[r.pid] = r
		kin = append(kin, Kin{PID: r.pid, PPID: r.ppid})
	}
	if _, ok := held[root]; !ok {
		return nil, errors.New("no such process")
	}
	var out []Held
	for _, pid := range append([]int{root}, under(kin, root)...) {
		r := held[pid]
		name := ""
		if b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm"); err == nil {
			name = strings.TrimSpace(string(b))
		}
		out = append(out, Held{PID: pid, PPID: r.ppid, Name: name, Bytes: r.bytes})
	}
	return out, nil
}
