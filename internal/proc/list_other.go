//go:build !windows

package proc

import "context"

// psList asks ps, in its POSIX form, which macOS, Linux and the BSDs all
// take: every process, its id and its whole command line.
func psList(ctx context.Context) ([]Process, error) {
	out, err := Ask(ctx, "ps", "-A", "-o", "pid=", "-o", "args=")
	if err != nil {
		return nil, err
	}
	return parseList(string(out)), nil
}

// psFamily is ps with each process's parent too.
func psFamily(ctx context.Context) ([]Kin, error) {
	out, err := Ask(ctx, "ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "args=")
	if err != nil {
		return nil, err
	}
	return parseFamily(string(out)), nil
}

// endFamily ends pid, then what it started as the listing saw it: npx
// leaves the server it ran when it ends.
func endFamily(pid int, kids []int) {
	_ = end(pid)
	for _, k := range kids {
		_ = end(k)
	}
}
