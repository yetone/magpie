//go:build !windows

package gateway

import "errors"

var errPlatformPTYFallback = errors.New("use unix pty")

// desktopShell is the system's own shell and what has it run a line.
func desktopShell() (bin, flag string) { return "/bin/sh", "-c" }

func desktopBin(bin, _ string) string { return bin }

func startPlatformPTY(_ string, _ []string, _ string, _ []string, _, _ int) (desktopPTYHandle, error) {
	return nil, errPlatformPTYFallback
}
