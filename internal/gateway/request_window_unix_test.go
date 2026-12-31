//go:build !windows

package gateway

import (
	"os"
	"syscall"
	"testing"
	"time"
)

// The windows' file is written with nothing locked a request needs: with
// the write held, by a FIFO nobody reads where the new file goes, the next
// requests are counted and answered.
func TestWindowFileHeldHoldsNoRequest(t *testing.T) {
	g := newWindowRig(t, 5, nil, "k1")
	path := windowsPath()
	g.s.rpms.keepAt(path)
	t.Cleanup(g.s.rpms.letGo)
	g.from("k1", "one")
	fifo := path + ".magpie-tmp"
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip(err)
	}
	wrote := make(chan struct{})
	go func() {
		defer close(wrote)
		g.s.rpms.saveWindows()
	}()
	// the write is under way once it has taken what waited
	rpmEventually(t, "the write", func() bool {
		g.s.rpms.mu.Lock()
		defer g.s.rpms.mu.Unlock()
		return !g.s.rpms.file.pending
	})
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		g.s.rpms.free("rw", reqLimits{window: 5, per: time.Hour})
	}()
	select {
	case <-answered:
	case <-time.After(20 * time.Second):
		t.Error("a request's look at its window waits for the file")
	}
	if !t.Failed() {
		g.from("k1", "two")
		select {
		case <-wrote:
			t.Error("the write ended: nothing held it")
		default:
		}
	}
	// let the write go: it is read, and ends
	f, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	select {
	case <-wrote:
	case <-time.After(20 * time.Second):
		t.Fatal("the write never ended")
	}
}
