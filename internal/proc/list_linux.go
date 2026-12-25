package proc

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// list reads /proc, not ps: a container's image often has no ps (magpie's
// own, on debian-slim, hasn't), and every listing failed there with
// "exec: "ps": executable file not found in $PATH" (hanzai on Discord).
// ps is asked only where /proc can't be read.
func list(ctx context.Context, _ string) ([]Process, error) {
	if ks, err := procKin("/proc"); err == nil {
		ps := make([]Process, 0, len(ks))
		for _, k := range ks {
			ps = append(ps, Process{PID: k.PID, Args: k.Args})
		}
		return ps, nil
	}
	return psList(ctx)
}

// family is list with each process's parent too.
func family(ctx context.Context) ([]Kin, error) {
	if ks, err := procKin("/proc"); err == nil {
		return ks, nil
	}
	return psFamily(ctx)
}

// procKin reads every process under root: its id, its parent and its
// command line as ps's args shows it, arguments joined by spaces, and
// "[name]" for one without any (a kernel thread, one that has ended). One
// that ends meanwhile is left out.
func procKin(root string) ([]Kin, error) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var ks []Kin
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		stat, err := os.ReadFile(filepath.Join(root, e.Name(), "stat"))
		if err != nil {
			continue
		}
		name, ppid, ok := statParent(stat)
		if !ok {
			continue
		}
		cmd, err := os.ReadFile(filepath.Join(root, e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		args := strings.TrimSpace(string(bytes.ReplaceAll(cmd, []byte{0}, []byte{' '})))
		if args == "" {
			args = "[" + name + "]"
		}
		ks = append(ks, Kin{PID: pid, PPID: ppid, Args: args})
	}
	if len(ks) == 0 {
		return nil, errors.New("no process in " + root)
	}
	return ks, nil
}

// statParent is a /proc/<pid>/stat line's command name and parent. The
// name can hold spaces and parentheses, so it ends at the last ')'.
func statParent(b []byte) (name string, ppid int, ok bool) {
	open, end := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if open < 0 || end < open {
		return "", 0, false
	}
	f := strings.Fields(string(b[end+1:]))
	if len(f) < 2 {
		return "", 0, false
	}
	ppid, err := strconv.Atoi(f[1])
	return string(b[open+1 : end]), ppid, err == nil
}
