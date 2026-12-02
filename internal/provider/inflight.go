package provider

import "sync"

// inFlight is work under way that other goroutines wait for. A waiter
// waits on a lock, not on a channel the work made: a channel made inside
// a test's synctest bubble is that bubble's, and a wait on it or a close
// of it from outside the bubble is a fatal error that takes the whole
// test binary down (#8086). A lock is no bubble's. A goroutine waiting
// on one is never durably blocked either, so a waiter in a bubble leaves
// the bubble's clock where it is while the work goes on: for work outside
// the bubble, as a wait on its channel did before; for work in the same
// bubble, a change: its clock stands still until the work ends, and work
// that itself waits on the bubble's clock would wait for good.
type inFlight struct {
	mu      sync.Mutex
	over    bool
	waiters map[*sync.Mutex]bool // each locked until the work ends or its waiter stops
}

// newInFlight is work begun. end is called once, when it ends.
func newInFlight() *inFlight { return &inFlight{} }

// end tells every waiter that the work ended.
func (f *inFlight) end() {
	f.mu.Lock()
	f.over = true
	for w := range f.waiters {
		w.Unlock()
	}
	f.waiters = nil
	f.mu.Unlock()
}

// ended is closed once the work has ended, or once stop is called, which
// the caller does when it is done waiting (defer it). The channel is the
// caller's own, closed by a goroutine the caller starts, so in the
// caller's bubble or in none; that goroutine waits on a lock of the
// caller's own, which end or stop frees, so a waiter that gives up leaves
// nothing behind.
func (f *inFlight) ended() (ended <-chan struct{}, stop func()) {
	c := make(chan struct{})
	f.mu.Lock()
	if f.over {
		f.mu.Unlock()
		close(c)
		return c, func() {}
	}
	w := new(sync.Mutex)
	w.Lock()
	if f.waiters == nil {
		f.waiters = map[*sync.Mutex]bool{}
	}
	f.waiters[w] = true
	f.mu.Unlock()
	go func() {
		w.Lock()
		close(c)
	}()
	return c, func() {
		f.mu.Lock()
		if f.waiters[w] {
			delete(f.waiters, w)
			w.Unlock()
		}
		f.mu.Unlock()
	}
}

// isOver says the work has ended, without waiting: for a caller that
// gives up on ended but takes what the work gave if it is there, which a
// channel from ended, closed by a goroutine of its own, may not say yet.
func (f *inFlight) isOver() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.over
}
