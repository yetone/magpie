//go:build !darwin && !linux

package agent

import (
	"context"
	"strings"

	"github.com/yetone/magpie/internal/proc"
)

// listRunningNow lists the processes a pgrep -f pattern matches, with how
// long each has run and its command line, from ps.
func listRunningNow(pat string) []runningProc {
	out, _ := proc.Ask(context.Background(), "pgrep", "-f", pat)
	pids := strings.Fields(string(out))
	if len(pids) == 0 {
		return nil
	}
	out, _ = proc.Ask(context.Background(), "ps", "-o", "etime=,command=", "-p", strings.Join(pids, ","))
	var ps []runningProc
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		et, cmd, _ := strings.Cut(strings.TrimSpace(l), " ")
		if up, ok := elapsed(et); ok {
			ps = append(ps, runningProc{up, strings.TrimSpace(cmd)})
		}
	}
	return ps
}
