package plugin

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// closingIn is a child's stdin that says when it is closed.
type closingIn struct {
	once   sync.Once
	closed chan struct{}
}

func newClosingIn() *closingIn { return &closingIn{closed: make(chan struct{})} }

func (c *closingIn) Write(p []byte) (int, error) { return len(p), nil }
func (c *closingIn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

// stoppedIdle is a fake host retired while it answered nothing, as a
// heavy host is (recycle) or a plugin update retires one (Restart), caught
// with its stdin closed and its child not yet gone: where the call of a
// caller handed the host just before was written to the closed stdin,
// "writing to the plugin host: write |1: file already closed" (#9495).
func stoppedIdle(t *testing.T) *fakeHost {
	t.Helper()
	f := newFakeHost(t)
	in := newClosingIn()
	f.in = in
	retired := make(chan struct{})
	go func() {
		defer close(retired)
		f.retire()
	}()
	select {
	case <-in.closed:
	case <-time.After(10 * time.Second):
		t.Fatal("an idle host retired did not close its stdin")
	}
	t.Cleanup(func() {
		// the child goes, as it does once its stdin closes
		f.fail(errHostGone)
		<-retired
	})
	return f
}

// A host retired while idle takes no call after: the call is turned away
// with nothing written, for the host that took over to answer.
func TestStoppedHostTakesNoCall(t *testing.T) {
	f := stoppedIdle(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := f.host.call(ctx, "providers", map[string]any{}, nil)
	if !errors.Is(err, errHostStopping) {
		t.Fatalf("a call to a host whose stdin is closed: %v, want errHostStopping", err)
	}
	if m := f.methods(); slices.Contains(m, "providers") {
		t.Fatalf("the call was written to a closed stdin: %v", m)
	}
	if _, _, err := f.host.begin(true); !errors.Is(err, errHostStopping) {
		t.Fatalf("a fetch to a host whose stdin is closed: %v, want errHostStopping", err)
	}
}

// A call whose host was replaced between get and the call goes to the host
// that took over, and a host handed out again is not asked twice.
func TestCallGoesToTheHostThatTookOver(t *testing.T) {
	old := stoppedIdle(t)
	next := newFakeHost(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() {
		for !slices.Contains(next.methods(), "providers") {
			if ctx.Err() != nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
		next.line(map[string]any{"id": 1, "result": map[string]any{"by": "next"}})
	}()
	hosts := []*host{old.host, next.host}
	var out struct{ By string }
	err := onHost(func() (*host, error) {
		h := hosts[0]
		hosts = hosts[1:]
		return h, nil
	}, func(h *host) error { return h.call(ctx, "providers", map[string]any{}, &out) })
	if err != nil || out.By != "next" {
		t.Fatalf("a call after its host was replaced: %v, answered by %q", err, out.By)
	}

	asked := 0
	err = onHost(func() (*host, error) { return old.host, nil }, func(h *host) error {
		asked++
		return h.call(ctx, "providers", map[string]any{}, nil)
	})
	if !errors.Is(err, errHostStopping) || asked != 1 {
		t.Fatalf("the same stopping host handed out again: %v, asked %d times", err, asked)
	}
}

// Finding a host idle and stopping it is one step with admitting a call:
// a call admitted keeps the host from being stopped as idle, and a host
// stopped as idle admits no call.
func TestIdleStopAndAdmitDoNotInterleave(t *testing.T) {
	for range 500 {
		f := newFakeHost(t)
		in := newClosingIn()
		f.in = in
		ready := make(chan struct{})
		var admitted, stopped bool
		var child, wg sync.WaitGroup
		// the child goes once its stdin closes, so stop returns
		child.Go(func() { <-in.closed; f.fail(errHostGone) })
		wg.Go(func() {
			<-ready
			_, _, err := f.host.admit(false)
			admitted = err == nil
		})
		wg.Go(func() {
			<-ready
			stopped = f.stopIfIdle()
		})
		close(ready)
		wg.Wait()
		_ = in.Close()
		child.Wait()
		if admitted && stopped {
			t.Fatal("a call was admitted to a host stopped as idle")
		}
	}
}

// A caller blocked in beginWait wakes immediately with errHostStopping when
// the host begins stopping, and releases any stream window it already held.
func TestBeginWaitWakesWhenHostStops(t *testing.T) {
	oldWindow, oldBudget := streamWindow, streamBudget
	oldReserve := rpcReserve
	streamWindow, streamBudget, rpcReserve = 1<<20, 1<<20, 1 // 1 stream window, 2 call slots
	t.Cleanup(func() { streamWindow, streamBudget, rpcReserve = oldWindow, oldBudget, oldReserve })

	f := newFakeHost(t)
	if _, _, err := f.host.begin(false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.host.begin(false); err != nil {
		t.Fatal(err)
	}
	errCh := make(chan error, 1)
	go func() {
		_, _, err := f.host.beginStream(context.Background())
		errCh <- err
	}()
	waitFor(t, "beginStream waiting on full slots", func() bool { return len(f.host.streams) == 1 })
	f.host.mu.Lock()
	f.host.markStopping()
	f.host.mu.Unlock()
	select {
	case err := <-errCh:
		if !errors.Is(err, errHostStopping) {
			t.Fatalf("beginStream on stopping host = %v, want errHostStopping", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("beginStream stayed blocked after host marked stopping")
	}
	if len(f.host.streams) != 0 {
		t.Fatalf("stream window leaked when host stopped: %d held", len(f.host.streams))
	}
}
