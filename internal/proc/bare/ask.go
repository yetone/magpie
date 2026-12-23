// Package bare is the part of proc that needs none of magpie's settings:
// asking a system tool (AskWith), on Unix making a command, and on macOS
// reading a process's memory. A program that runs nothing else, the helper
// (internal/helperexe/cmd), uses it in place of proc, which links settings
// and through it catalog, redact and edit, for a WSL switch that is
// Windows-only: 1.5 MB of program and 21 package inits at every start of a
// helper.
package bare

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// AskWith runs a system tool (ps, lsof, pgrep), made by command, for what
// it prints, and returns once ctx ends whether or not the tool has. A
// tool's time running out kills it, and exec's Wait then waits for the
// kill to take: a process in an uninterruptible wait in the kernel (ps -A
// on a Mac with a stale NFS mount) isn't ended by SIGKILL, and Wait waited
// on it for good, its caller with it. Read on a request, that held the
// request's slot for good, one more each turn, until every request waited
// and was refused (mayne_wong on X). A tool past its time is left to end
// in the background, and until it has, the same question is answered at
// once with an error rather than asked again: a tool stuck so stays stuck,
// and each one asked would hold a thread.
//
// A ctx with no deadline is given askLongest.
func AskWith(ctx context.Context, command func(context.Context, string, ...string) *exec.Cmd, name string, args ...string) ([]byte, error) {
	key := strings.Join(append([]string{name}, args...), "\x00")
	asks.Lock()
	since, stuck := asks.stuck[key]
	asks.Unlock()
	if stuck {
		return nil, fmt.Errorf("%s, asked %s ago, hasn't ended though its time ran out", name, time.Since(since.at).Round(time.Second))
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, askLongest)
		defer cancel()
	}
	cmd := command(ctx, name, args...)
	run := askRun // read here: a test's own is put back as it ends
	type answer struct {
		out []byte
		err error
	}
	done := make(chan answer, 1)
	left := false // under asks: given up on, counted in stuck
	go func() {
		out, err := run(cmd)
		asks.Lock()
		if left {
			if s := asks.stuck[key]; s.n > 1 {
				s.n--
				asks.stuck[key] = s
			} else {
				delete(asks.stuck, key)
			}
		}
		// sent under asks, which the caller giving up holds as it looks
		done <- answer{out, err}
		asks.Unlock()
	}()
	select {
	case a := <-done:
		return a.out, a.err
	case <-ctx.Done():
	}
	asks.Lock()
	defer asks.Unlock()
	select {
	case a := <-done: // it ended as the time ran out
		return a.out, a.err
	default:
	}
	left = true
	s := asks.stuck[key]
	if s.n == 0 {
		s.at = time.Now()
	}
	s.n++
	asks.stuck[key] = s
	return nil, fmt.Errorf("%s: %w", name, ctx.Err())
}

// askLongest is how long AskWith waits for a tool given no deadline.
var askLongest = 10 * time.Second

// askRun runs an ask's command to its end; a var so a test can stand in a
// process that a kill doesn't end.
var askRun = func(cmd *exec.Cmd) ([]byte, error) { return cmd.Output() }

// asks are the questions whose tool outlived its time, and since when.
var asks = struct {
	sync.Mutex
	stuck map[string]stuckAsk
}{stuck: map[string]stuckAsk{}}

type stuckAsk struct {
	at time.Time
	n  int
}
