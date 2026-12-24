//go:build !windows

package proc

import (
	"context"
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
// well: on Windows it does already (cancelTree). For a command whose
// children outlive it to no use, as the git clone Bun runs for a plugin
// does. cmd is killed, and they are asked to end (SIGTERM), as git then
// takes away what it had of a clone. It is no group of its own: Ctrl+C in a
// terminal still reaches it, and a password ssh asks for can be typed.
func EndWithChildren(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		// a Mac at a load of 100 took 1.7s to list them
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		ps, lerr := family(ctx)
		cancel()
		err := cmd.Process.Kill()
		if lerr == nil {
			for _, pid := range under(ps, cmd.Process.Pid) {
				_ = end(pid)
			}
		}
		return err
	}
}
