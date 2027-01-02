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
	// a minute at the most however many long requests come, or twice when
	// some were still held the first time.
	settleApart = time.Minute
	// settleWorth is how much the heap has to have grown for a collection:
	// what three requests of 4 MB take, with room to spare, and one alone
	// doesn't, which would spend the minute others may need.
	settleWorth = 16 << 20
	// settleLeft is the same for the second time within a minute: the first
	// took the rest, and what is left is the held requests themselves.
	settleLeft = 8 << 20
)

// settleAfter is how long after the last long request it is done. A variable
// for the tests: see TestMain.
var settleAfter = 3 * time.Second

// settledMemory is a Server's handing back of what long requests left.
type settledMemory struct {
	mu   sync.Mutex
	due  *time.Timer   // the look to come, or nil
	read time.Duration // when a long request was last read, its conversation let go or its reply spoke (monoNow)
	gave time.Duration // when memory was last handed back; 0 never
	// waits is the bytes of the long requests whose replies haven't spoken
	// yet. Until then a request is held, to be asked with again.
	waits uint64
	looks int // how often the heap has been looked at
	// again is that memory was handed back with such requests held: what
	// their replies let go of is handed back too, without waiting the minute.
	again bool
	// base is the heap before the long requests came, or right after it was
	// last handed back: what they left is what it has grown by. What the
	// last collection found alive doesn't say it, since one in the middle of
	// a burst finds everything of it alive.
	base uint64
	// for the tests: heapHeld and debug.FreeOSMemory when nil
	held    func() uint64
	release func()
}

// longComes is told of each request whose body is about to be read and may be
// long, for what the heap takes before it. Once it has been read is too late:
// of requests that come together the others are half read by then.
func (s *Server) longComes() {
	m := &s.settled
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.due != nil { // others came before
		return
	}
	if now := m.heap(); m.base == 0 || now < m.base {
		m.base = now
	}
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
		m.due = time.AfterFunc(m.wait(m.read), s.settle)
	}
}

// longWaits is told that a request of n bytes is held for its reply, and
// gives what to call once the reply speaks or is over; called again, that
// does nothing. A heap looked at in between, with the request still in it, is
// looked at once more then.
func (s *Server) longWaits(n int) (spoke func()) {
	if n < longRequest {
		return func() {}
	}
	m := &s.settled
	m.mu.Lock()
	defer m.mu.Unlock()
	m.waits += uint64(n)
	looks := m.looks
	return sync.OnceFunc(func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.waits -= uint64(n)
		if m.looks != looks && m.due == nil { // looked at while it was held
			m.read = monoNow()
			m.due = time.AfterFunc(m.wait(m.read), s.settle)
		}
	})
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
	if m.gave != 0 && !m.again {
		wait = max(wait, settleApart-(now-m.gave))
	}
	return wait
}

// settle hands back what long requests left, when none has come for
// settleAfter and the heap has grown enough, and waits out the rest otherwise.
// With requests still held for their replies that is what reading them took,
// and the second time within the minute is for what the replies let go of. It
// isn't spent while most are held: one takes about three times its bytes, as it
// came, as read and as it goes out. A reply that speaks has the heap looked at
// once more (longWaits).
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
	m.looks++
	first := m.gave == 0 || now-m.gave >= settleApart // within the minute
	worth := m.base + settleWorth
	if !first { // what those still waiting hold, and as much again let go of
		worth = m.base + settleLeft + 6*m.waits
	}
	if m.heap() < worth {
		m.mu.Unlock()
		return
	}
	m.again = first && m.waits > 0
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
