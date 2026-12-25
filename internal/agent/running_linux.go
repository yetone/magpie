package agent

import (
	"context"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// listRunningNow lists the processes a pgrep -f pattern matches, with how
// long each has run and its command line, from /proc: a container's image
// often has no pgrep and no ps, and every agent read as not running there.
func listRunningNow(pat string) []runningProc {
	found, _ := proc.Matching(context.Background(), pat)
	var ps []runningProc
	now := time.Now()
	for _, p := range found {
		start, err := proc.Started(p.PID)
		if err != nil {
			// gone since it was listed
			continue
		}
		ps = append(ps, runningProc{max(now.Sub(start), 0), p.Args})
	}
	return ps
}
