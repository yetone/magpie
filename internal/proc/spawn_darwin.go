//go:build darwin && cgo

package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// RunOf is cmd.Run for a command magpie runs again and again while nobody
// asks for anything: who an agent is signed in as, a keychain item, the
// login shell's PATH. It comes to what cmd.Run does, and starts the program
// with posix_spawn, not fork.
//
// os/exec forks on macOS, and fork copies magpie's memory map: every page
// written since is a fault the next write to it pays for. Go's garbage
// collector writes its marks into the pages of small objects themselves, so
// the collection after each child faulted on nearly all of them, at twice
// its time and more (with 305 MB live, 93 ms of CPU became 180 to 205, and
// 20 faults 19,000). posix_spawn copies nothing.
//
// One difference is left to the child: Go raises its own limit of open
// files, and has only a forked child begin with the one magpie was started
// with.
func RunOf(cmd *exec.Cmd) error {
	if cmd.Process != nil {
		return errors.New("exec: already started")
	}
	if ran, err := runSpawned(cmd); ran {
		return err
	}
	return cmd.Run()
}

// OutputOf is cmd.Output as RunOf runs it.
func OutputOf(cmd *exec.Cmd) ([]byte, error) {
	if cmd.Stdout != nil {
		return cmd.Output() // which refuses it
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	var said *ends
	if cmd.Stderr == nil {
		said = &ends{}
		cmd.Stderr = said
	}
	err := RunOf(cmd)
	if exit, ok := err.(*exec.ExitError); ok && said != nil {
		exit.Stderr = said.bytes()
	}
	return out.Bytes(), err
}

// CombinedOutputOf is cmd.CombinedOutput as RunOf runs it.
func CombinedOutputOf(cmd *exec.Cmd) ([]byte, error) {
	if cmd.Stdout != nil || cmd.Stderr != nil {
		return cmd.CombinedOutput() // which refuses it
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := RunOf(cmd)
	return out.Bytes(), err
}

// runSpawned runs cmd to its end. ran is false when nothing was started,
// cmd as it was given: one posix_spawn can't start as os/exec would, and
// one that can't be started, whose error os/exec words.
func runSpawned(cmd *exec.Cmd) (ran bool, err error) {
	ctx, known := contextOf(cmd)
	if !known || !spawnable(cmd) || ctx == nil && cmd.Cancel != nil || ctx != nil && ctx.Err() != nil {
		return false, nil
	}
	env := cmd.Environ()
	var std stdio
	defer std.close()
	if !std.open(cmd) {
		return false, nil
	}
	pid, err := spawn(cmd, env, std.files, asMagpie, cmd.SysProcAttr != nil)
	if err != nil {
		return false, nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return true, err // never, on Unix
	}
	cmd.Process = p
	copied := std.copy()

	type end struct {
		state *os.ProcessState
		err   error
	}
	exited := make(chan end, 1)
	go func() {
		state, err := p.Wait()
		exited <- end{state, err}
	}()
	var over <-chan struct{}
	if ctx != nil && (cmd.Cancel != nil || cmd.WaitDelay != 0) {
		over = ctx.Done()
	}
	var e end
	var cut error             // what ctx's end came to
	var late <-chan time.Time // WaitDelay after ctx ended, or cmd did
	select {
	case e = <-exited:
	case <-over:
		if cmd.Cancel != nil {
			switch err := cmd.Cancel(); {
			case err == nil:
				cut = ctx.Err()
			case !errors.Is(err, os.ErrProcessDone):
				cut = fmt.Errorf("exec: canceling Cmd: %w", err)
			}
		}
		if cmd.WaitDelay != 0 {
			late = time.After(cmd.WaitDelay)
		}
		select {
		case e = <-exited:
		case <-late:
			_ = p.Kill()
			late = time.After(0) // nor are its pipes waited for
			e = <-exited
		}
	}
	cmd.ProcessState = e.state
	switch err = e.err; {
	case err == nil && !e.state.Success():
		err = &exec.ExitError{ProcessState: e.state}
	case err == nil:
		err = cut
	}
	if copied == nil {
		return true, err
	}
	if late == nil && cmd.WaitDelay != 0 {
		late = time.After(cmd.WaitDelay)
	}
	var lost error
	select {
	case lost = <-copied:
	case <-late:
		// what cmd started still holds them
		std.close()
		<-copied
		lost = exec.ErrWaitDelay
	}
	if err == nil {
		err = lost
	}
	return true, err
}

// contextType is context.Context, which exec.Cmd keeps in a field of its
// own.
var contextType = reflect.TypeFor[context.Context]()

// contextOf is the context cmd was made with, nil for none. os/exec gives
// no way to ask for it; known is false when this Go keeps it otherwise, and
// os/exec then runs the command.
func contextOf(cmd *exec.Cmd) (ctx context.Context, known bool) {
	f := reflect.ValueOf(cmd).Elem().FieldByName("ctx")
	if !f.IsValid() || f.Type() != contextType {
		return nil, false
	}
	return *(*context.Context)(unsafe.Pointer(f.UnsafeAddr())), true
}

// spawnable is whether posix_spawn starts cmd as os/exec would.
func spawnable(cmd *exec.Cmd) bool {
	if cmd.Err != nil || cmd.ProcessState != nil || len(cmd.ExtraFiles) > 0 || len(cmd.Args) == 0 {
		return false
	}
	// a session of its own (ownGroup) is all that is asked of one here
	if a := cmd.SysProcAttr; a != nil && *a != (syscall.SysProcAttr{Setsid: true}) {
		return false
	}
	// looked up from Dir or from here
	if !filepath.IsAbs(cmd.Path) {
		return false
	}
	// C ends a string at it
	nul := func(s string) bool { return strings.IndexByte(s, 0) >= 0 }
	if nul(cmd.Path) || nul(cmd.Dir) {
		return false
	}
	for _, list := range [][]string{cmd.Args, cmd.Env} {
		for _, s := range list {
			if nul(s) {
				return false
			}
		}
	}
	return true
}

// stdio is a command's stdin, stdout and stderr as os/exec has them: a file
// is given as it is, anything else goes over a pipe magpie copies.
type stdio struct {
	files  [3]*os.File // the child's, nil for the null device
	theirs []*os.File  // the pipe ends made for the child
	ours   []*os.File  // and magpie's
	copies []func() error
}

// open makes cmd's files, and is false when it couldn't, or when one has a
// number the child's own stand at. Only the child's are asked their number:
// that has a file block, and Close wouldn't end a read of magpie's.
func (s *stdio) open(cmd *exec.Cmd) bool {
	given := func(f *os.File) bool { return f != nil && f.Fd() > 2 }
	switch in := cmd.Stdin.(type) {
	case nil:
	case *os.File:
		if s.files[0] = in; !given(in) {
			return false
		}
	default:
		r, w, err := os.Pipe()
		if err != nil {
			return false
		}
		s.files[0], s.theirs, s.ours = r, append(s.theirs, r), append(s.ours, w)
		if !given(r) {
			return false
		}
		s.copies = append(s.copies, func() error {
			_, err := io.Copy(w, in)
			if errors.Is(err, syscall.EPIPE) {
				err = nil // it didn't read all of it
			}
			if shut := w.Close(); err == nil {
				err = shut
			}
			return err
		})
	}
	for i, out := range []io.Writer{cmd.Stdout, cmd.Stderr} {
		if i == 1 && out != nil && same(out, cmd.Stdout) {
			s.files[2] = s.files[1]
			continue
		}
		switch out := out.(type) {
		case nil:
		case *os.File:
			if s.files[i+1] = out; !given(out) {
				return false
			}
		default:
			r, w, err := os.Pipe()
			if err != nil {
				return false
			}
			s.files[i+1], s.theirs, s.ours = w, append(s.theirs, w), append(s.ours, r)
			if !given(w) {
				return false
			}
			s.copies = append(s.copies, func() error {
				_, err := io.Copy(out, r)
				r.Close() // if out failed, the child isn't left writing
				return err
			})
		}
	}
	return true
}

// same is whether a and b are one writer; two that can't be compared aren't.
func same(a, b io.Writer) bool {
	defer func() { _ = recover() }()
	return a == b
}

// copy closes the child's ends and begins the copies; what it returns has
// their first error once every one is done, nil when there are none.
func (s *stdio) copy() <-chan error {
	for _, f := range s.theirs {
		f.Close()
	}
	s.theirs = nil
	if len(s.copies) == 0 {
		return nil
	}
	each := make(chan error, len(s.copies))
	for _, c := range s.copies {
		go func() { each <- c() }()
	}
	all := make(chan error, 1)
	go func() {
		var first error
		for range cap(each) {
			if err := <-each; first == nil {
				first = err
			}
		}
		all <- first
	}()
	return all
}

func (s *stdio) close() {
	for _, f := range append(s.theirs, s.ours...) {
		f.Close()
	}
	s.theirs, s.ours = nil, nil
}

// ends keeps the beginning and the end of what is written to it, endsKeep
// of each: what an ExitError says of a command's stderr.
type ends struct {
	head, tail []byte
	left       int64 // out between them
}

const endsKeep = 32 << 10

func (e *ends) Write(p []byte) (int, error) {
	n := len(p)
	if room := endsKeep - len(e.head); room > 0 {
		took := min(room, len(p))
		e.head = append(e.head, p[:took]...)
		p = p[took:]
	}
	e.tail = append(e.tail, p...)
	if over := len(e.tail) - endsKeep; over > 0 {
		e.left += int64(over)
		e.tail = append(e.tail[:0], e.tail[over:]...)
	}
	return n, nil
}

func (e *ends) bytes() []byte {
	if e.left == 0 {
		return append(e.head, e.tail...)
	}
	said := fmt.Appendf(e.head, "\n... omitting %d bytes ...\n", e.left)
	return append(said, e.tail...)
}
