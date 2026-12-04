//go:build !windows && !darwin

package proc

import (
	"context"
	"os"
	"runtime"
)

// osResidents lists every process this user can see with its parent and
// resident memory: Linux's /proc/<pid>/stat, one `ps -A` (through Ask)
// elsewhere.
func osResidents(int) ([]resident, error) {
	if runtime.GOOS == "linux" || runtime.GOOS == "android" {
		if rows, err := procResidents("/proc", int64(os.Getpagesize())); err == nil {
			return rows, nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), rssLongest)
	defer cancel()
	out, err := Ask(ctx, "ps", "-A", "-o", "pid=,ppid=,rss=")
	if err != nil {
		return nil, err
	}
	return parseResidents(string(out)), nil
}
