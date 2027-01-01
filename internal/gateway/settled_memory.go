package gateway

import (
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"time"
)

// A burst of long requests (an agent's conversation of some megabytes, a few
// of them at once) is read, routed and sent within a second or two, and what
// that took stays with the process while their answers stream: minutes, for
// an agent's. After eight requests of 4 MB the process stood at 110 to 160 MB
// for as long as their answers streamed, 40 to 80 MB of it for nothing: an
// answer's lines hardly bring the next collection nearer. So once no long
// request has come for settleAfter, what the burst left is handed back.

const (
	// longRequest is the least request that leaves enough to settle after.
	longRequest = 1 << 20
	// settleApart is how long apart memory is handed back at the least: a
	// collection, and the pages the next burst asks for again, are paid once
	// a minute at the most however many long requests come.
	settleApart = time.Minute
	// settleWorth is how much the heap has to have grown for a collection.
	settleWorth = 32 << 20
)

// settleAfter is how long after the last long request it is done. A variable
// for the tests: see TestMain.
var settleAfter = 3 * time.Second

// settledMemory is a Server's handing back of what long requests left.
type settledMemory struct {
	mu   sync.Mutex
	due  *time.Timer   // the look to come, or nil
	read time.Duration // when a long request was last read, or its conversation let go (monoNow)
	gave time.Duration // when memory was last handed back; 0 never
	// base is the heap before the long requests came, or right after it was
	// last handed back: what they left is what it has grown by. What the
	// last collection found alive doesn't say it, since one in the middle of
	// a burst finds everything of it alive.
	base uint64
	// for the tests: heapHeld and debug.FreeOSMemory when nil
	held    func() uint64
	release func()
}

// longRead is told of each request's body once it has been read.
func (s *Server) longRead(n int) {
	if n < longRequest {
		return
	}
	m := &s.settled
	m.mu.Lock()
	defer m.mu.Unlock()
	m.read = monoNow()
	if m.due == nil {
		if now := m.heap(); m.base == 0 || now < m.base {
			m.base = now
		}
		m.due = time.AfterFunc(m.wait(m.read), s.settle)
	}
}

// longLet is told that the conversation read from a request of n bytes was
// let go, by a reply that began at the time given. When memory has been handed
// back since then, base counts the conversation: it is taken off, so that what
// it leaves is seen as what the heap has grown by. Before that, the look to
// come finds it gone.
func (s *Server) longLet(n int, began time.Duration) {
	if n < longRequest {
		return
	}
	m := &s.settled
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gave <= began {
		return
	}
	m.read = monoNow()
	m.base = max(m.base, uint64(n)+1) - uint64(n) // 0 is none yet
	if m.due == nil {
		m.due = time.AfterFunc(m.wait(m.read), s.settle)
	}
}

// heap is how much the heap takes now.
func (m *settledMemory) heap() uint64 {
	if m.held != nil {
		return m.held()
	}
	return heapHeld()
}

// wait is how long it is from now until memory may be handed back. Called
// with mu held.
func (m *settledMemory) wait(now time.Duration) time.Duration {
	wait := settleAfter - (now - m.read)
	if m.gave != 0 {
		wait = max(wait, settleApart-(now-m.gave))
	}
	return wait
}

// settle hands back what long requests left, when none has come for
// settleAfter and the heap has grown enough, and waits out the rest otherwise.
func (s *Server) settle() {
	defer contained("the handing back of what long requests left")
	m := &s.settled
	m.mu.Lock()
	now := monoNow()
	if wait := m.wait(now); wait > 0 {
		m.due = time.AfterFunc(wait, s.settle)
		m.mu.Unlock()
		return
	}
	m.due = nil
	if m.heap() < m.base+settleWorth {
		m.mu.Unlock()
		return
	}
	m.gave = now
	release := m.release
	if release == nil {
		release = debug.FreeOSMemory
	}
	m.mu.Unlock()
	release()
	m.mu.Lock()
	m.base = m.heap()
	m.mu.Unlock()
}

// heapHeld is what the heap takes of the system's memory for what is alive in
// it, what nothing holds any more and its free pages not handed back yet.
func heapHeld() uint64 {
	s := []metrics.Sample{
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"},
	}
	metrics.Read(s)
	var held uint64
	for _, m := range s {
		if m.Value.Kind() == metrics.KindUint64 {
			held += m.Value.Uint64()
		}
	}
	return held
}
