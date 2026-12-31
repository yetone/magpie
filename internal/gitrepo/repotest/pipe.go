//go:build !windows

package repotest

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Pipe makes a named pipe at p, and its folder. Nobody writes in it: whoever
// opens it to read waits for ever.
func Pipe(t testing.TB, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skipf("no named pipe here: %v", err)
	}
}

// Answers runs look, which is to end without opening any of pipes: a look one
// of them holds is an error, and is let go before the test ends.
func Answers(t testing.TB, look func(), pipes ...string) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); look() }()
	select {
	case <-done:
		return
	case <-time.After(20 * time.Second):
		t.Errorf("held for 20s by one of %q, which nobody writes in", pipes)
	}
	for end := time.Now().Add(time.Minute); time.Now().Before(end); {
		var held []int
		for _, p := range pipes {
			// refused while nobody reads it
			if fd, err := syscall.Open(p, syscall.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
				held = append(held, fd)
			}
		}
		time.Sleep(20 * time.Millisecond)
		for _, fd := range held {
			syscall.Close(fd)
		}
		select {
		case <-done:
			return
		default:
		}
	}
	t.Error("the look is still held a minute after the pipes had a writer")
}
