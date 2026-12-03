package applog

import (
	"os"
	"runtime/debug"
	"sync"

	"golang.org/x/sys/windows"
)

// The app opened from the Start menu is a GUI program with no standard
// streams. The runtime writes a fatal error's reason ("fatal error:
// concurrent map writes", "runtime: out of memory", a native crash's
// "Exception 0xc0000005") to stderr before it counts itself as crashing,
// so SetCrashOutput gets the trace but never the reason, and on Windows
// that stderr is nowhere. Such a process has its stderr pointed at the log
// instead: the runtime then writes the whole crash there, and the crash
// output is left off so it isn't written twice. A magpie run with a stderr
// of its own (a terminal, a pipe, a file) keeps it, and the crash output
// as on every other system.

var (
	errOnce sync.Once
	errNone bool           // this process started with no stderr of its own
	errWas  windows.Handle // the stderr it started with
	errMu   sync.Mutex
	errDup  windows.Handle // the log's handle stderr points at, 0 for none
)

// stderrless says this process started with no stderr anyone reads: none
// at all, or the NUL device.
func stderrless() bool {
	errOnce.Do(func() {
		h, err := windows.GetStdHandle(windows.STD_ERROR_HANDLE)
		errWas = h
		if err != nil || h == 0 || h == windows.InvalidHandle {
			errNone = true
			return
		}
		switch t, err := windows.GetFileType(h); {
		case err != nil || t == windows.FILE_TYPE_UNKNOWN:
			errNone = true
		case t == windows.FILE_TYPE_CHAR:
			// a character device that is no console is NUL
			var mode uint32
			errNone = windows.GetConsoleMode(h, &mode) != nil
		}
	})
	return errNone
}

// crashTo has a crash written to f, the log, or to no file with nil.
func crashTo(f *os.File) {
	if !stderrless() {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
		return
	}
	errMu.Lock()
	defer errMu.Unlock()
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	next, dup := errWas, windows.Handle(0)
	if f != nil {
		p := windows.CurrentProcess()
		if err := windows.DuplicateHandle(p, windows.Handle(f.Fd()), p, &dup, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
			// the trace at least, as before
			_ = debug.SetCrashOutput(f, debug.CrashOptions{})
			dup = 0
		} else {
			next = dup
		}
	}
	_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, next)
	if errDup != 0 {
		_ = windows.CloseHandle(errDup)
	}
	errDup = dup
}
