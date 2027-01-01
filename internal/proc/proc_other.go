//go:build !windows

package proc

import (
	"os/exec"
	"slices"
	"sync"
	"time"
)

// hide has nothing to do: only Windows gives a child a window of its own.
func hide(*exec.Cmd) {}

// batch has nothing to do: only Windows runs a script through cmd.exe.
func batch(cmd *exec.Cmd) string { return cmd.Path }

// cancelTree has nothing to do: a Unix command that should take what it
// started with it is a probe, which leads a group of its own.
func cancelTree(*exec.Cmd) {}

// EndWithChildren has cmd's context, when it ends, end what cmd started as
// well, then calls ended with the command lines of what was ended. For a
// command whose children outlive it to no use, as the git clone Bun runs
// for a plugin does. cmd is killed, and they are asked to end (SIGTERM);
// one that has cmd's death kill it (Linux's PR_SET_PDEATHSIG, as Bun has
// git) may have had no time to take away what it wrote, which is for ended
// to do. It is no group of its own: Ctrl+C in a terminal still reaches it,
// and a password ssh asks for can be typed.
func EndWithChildren(cmd *exec.Cmd, ended func(args []string)) {
	endWithChildren(cmd, ended, startedLongest, commandLine)
}

// endWithChildren is EndWithChildren, with how long what cmd started is
// looked for and how each one's command line is read.
func endWithChildren(cmd *exec.Cmd, ended func(args []string), longest time.Duration, read func(pid int) string) {
	cmd.Cancel = func() error {
		kids := startedUnder(cmd.Process.Pid, longest, read)
		err := cmd.Process.Kill()
		var args []string
		for _, k := range kids {
			_ = end(k.PID)
			if k.Args != "" {
				args = append(args, k.Args)
			}
		}
		ended(args)
		return err
	}
}

// startedUnder are the processes started under pid, at any depth, nearest
// first, each with its command line as read reads it. It asks the kernel,
// about these alone: ps -A, which reads every process's, hung for a minute
// on a Mac at a load of 500, and what was to be ended lived on (#11418).
// What is known once longest has passed is its answer: every process found,
// with the command lines read by then. A busy Mac took that long over them,
// and when that answered nothing, git was left running with its half clone
// (#11581, #11622).
func startedUnder(pid int, longest time.Duration, read func(pid int) string) []Kin {
	var (
		mu   sync.Mutex
		kids []Kin
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		all, err := osParents(pid)
		if err != nil {
			return
		}
		found := under(all, pid)
		mu.Lock()
		kids = make([]Kin, len(found))
		for i, k := range found {
			kids[i].PID = k
		}
		mu.Unlock()
		var wg sync.WaitGroup
		for i, k := range found {
			wg.Go(func() {
				args := read(k)
				mu.Lock()
				kids[i].Args = args
				mu.Unlock()
			})
		}
		wg.Wait()
	}()
	select {
	case <-done:
	case <-time.After(longest):
	}
	mu.Lock()
	defer mu.Unlock()
	return slices.Clone(kids)
}

const startedLongest = 10 * time.Second
