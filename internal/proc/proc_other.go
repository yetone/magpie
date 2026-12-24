//go:build !windows

package proc

import (
	"os/exec"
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
	cmd.Cancel = func() error {
		kids := startedUnder(cmd.Process.Pid)
		err := cmd.Process.Kill()
		var args []string
		for _, k := range kids {
			_ = end(k.PID)
			args = append(args, k.Args)
		}
		ended(args)
		return err
	}
}

// startedUnder are the processes started under pid, at any depth, nearest
// first, each with its command line. It asks the kernel, about these alone:
// ps -A, which reads every process's, hung for a minute on a Mac at a load
// of 500, and what was to be ended lived on (#11418). None when even that
// takes startedLongest.
func startedUnder(pid int) []Kin {
	done := make(chan []Kin, 1)
	go func() {
		rows, err := osResidents(pid)
		if err != nil {
			done <- nil
			return
		}
		all := make([]Kin, 0, len(rows))
		for _, r := range rows {
			all = append(all, Kin{PID: r.pid, PPID: r.ppid})
		}
		var kids []Kin
		for _, k := range under(all, pid) {
			kids = append(kids, Kin{PID: k, Args: commandLine(k)})
		}
		done <- kids
	}()
	select {
	case kids := <-done:
		return kids
	case <-time.After(startedLongest):
		return nil
	}
}

const startedLongest = 10 * time.Second
