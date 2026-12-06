//go:build !windows

package applog

import (
	"errors"
	"syscall"
)

// pidState says whether a process pid runs.
func pidState(pid int) int {
	switch err := syscall.Kill(pid, 0); {
	case err == nil:
		return procRuns
	case errors.Is(err, syscall.ESRCH):
		return procGone
	default:
		return procUnknown // another user's (EPERM): not ours, but not known gone
	}
}

// systemRecord is what the system recorded of the run m's end; only
// Windows' event log is read.
func systemRecord(runMark) string { return "" }
