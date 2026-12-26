//go:build !windows

package gateway

import (
	"os"
	"os/exec"
)

// newChromePipe is one of the browser's pipes, by its two ends.
func newChromePipe(bool) (reads, writes *os.File, err error) { return os.Pipe() }

func (e *chromeEnds) args() []string { return []string{"--remote-debugging-pipe"} }

// give has cmd's process inherit the ends, as its 3 and 4.
func (e *chromeEnds) give(cmd *exec.Cmd) { cmd.ExtraFiles = []*os.File{e.hears, e.says} }
