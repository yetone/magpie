//go:build !windows

package bare

import (
	"context"
	"os/exec"
	"time"
)

// Command is proc.Command on Unix, where a command has no window to hide,
// no batch script to wrap and, but for one named wsl, no WSL switch to
// read: exec's own.
func Command(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

// Ask is proc.Ask on Unix: AskWith, the command exec's own, its pipes
// closed a moment after a kill as proc's are.
func Ask(ctx context.Context, name string, args ...string) ([]byte, error) {
	return AskWith(ctx, commandContext, name, args...)
}

func commandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 2 * time.Second
	return cmd
}
