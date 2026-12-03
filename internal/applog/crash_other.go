//go:build !windows

package applog

import (
	"os"
	"runtime/debug"
)

// crashTo has a crash's trace written to f, the log, or to no file with
// nil. A fatal error's reason goes to stderr alone (crash_windows.go), and
// crashIn names the crash without it.
func crashTo(f *os.File) { _ = debug.SetCrashOutput(f, debug.CrashOptions{}) }
