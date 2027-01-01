//go:build darwin || linux

package mcpnap

import (
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Input is f, the pipe an agent writes s's messages to, one to a line, for
// a reader that asks for more only when it has handed on every whole line:
// between two of them s may nap. small names the helper program, "" when
// this magpie has none. What s kept over a nap is restored first.
func Input(f *os.File, small func() string, exec Exec, s Server) io.Reader {
	r := &input{f: f, small: small, exec: exec, s: s, wait: quiet, between: true}
	n, ok := readNote(os.Getenv(envKept))
	os.Unsetenv(envOf)
	os.Unsetenv(envKept)
	if ok {
		r.wait = n.next(time.Now())
		s.Restore(n.kept)
	}
	return r
}

type input struct {
	f       *os.File
	small   func() string
	exec    Exec
	s       Server
	wait    time.Duration
	between bool // what was read so far ends with a line
	stay    bool // napping didn't work here
}

func (r *input) Read(p []byte) (int, error) {
	for r.between && !r.stay && !ready(fd(r.f), r.wait) {
		if kept, ok := r.s.Keep(); ok {
			r.nap(kept)
		}
	}
	n, err := r.f.Read(p)
	if n > 0 {
		r.between = p[n-1] == '\n'
	}
	return n, err
}

// nap turns this process into the helper program. It returns only when
// that failed, and then the server stays the magpie it is.
func (r *input) nap(kept string) {
	r.stay = true
	small := r.small()
	exe, err := os.Executable()
	if small == "" || err != nil {
		return
	}
	r.exec(small, os.Args, append(os.Environ(), envOf+"="+exe, envKept+"="+note{r.wait, time.Now(), kept}.String()))
}

// Napping reports whether this process is a server's nap.
func Napping() bool { return os.Getenv(envOf) != "" }

// Wait is the nap: it ends with the agent, or in the server again once
// there is something to read, which is left for it.
func Wait() error {
	for !ready(syscall.Stdin, time.Hour) {
	}
	if n, err := unix.IoctlGetInt(syscall.Stdin, unread); err == nil && n == 0 {
		return nil // the agent's end is closed
	}
	server := []string{os.Getenv(envOf)}
	if strings.Contains(os.Args[0], "/") {
		// an install that keeps each version in a folder of its own may take
		// that one away; the path the agent starts it by is still right
		server = append(server, os.Args[0])
	}
	// magpie may be missing for a moment, while an update puts the new one
	// in its place
	for began := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		var err error
		for _, exe := range server {
			err = syscall.Exec(exe, os.Args, os.Environ())
		}
		if time.Since(began) > 30*time.Second {
			return err
		}
	}
}

// fd is f's descriptor. f.Fd() would make the pipe a blocking one, for
// whoever else has it too.
func fd(f *os.File) int {
	n := -1
	if c, err := f.SyscallConn(); err == nil {
		c.Control(func(fd uintptr) { n = int(fd) })
	}
	return n
}

// ready waits up to d for fd to have something to read or to end. What it
// can't tell counts as ready: the read then says what is wrong.
func ready(fd int, d time.Duration) bool {
	if fd < 0 || fd >= unix.FD_SETSIZE {
		return true
	}
	for until := time.Now().Add(d); ; {
		left := time.Until(until)
		if left <= 0 {
			return false
		}
		var set unix.FdSet
		set.Set(fd)
		tv := unix.NsecToTimeval(int64(left))
		n, err := unix.Select(fd+1, &set, nil, nil, &tv)
		if err != nil && err != unix.EINTR {
			return true
		}
		if err == nil && n > 0 {
			return true
		}
	}
}
