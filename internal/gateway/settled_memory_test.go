package gateway

import (
	"net/http/httptest"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// settling is a server whose long requests are settled after rest, with a
// heap of its own of 100 MB, and how often it has handed memory back. That
// leaves 100 MB again.
func settling(t *testing.T, rest time.Duration) (s *Server, heap *atomic.Uint64, gave *atomic.Int32) {
	t.Helper()
	was := settleAfter
	settleAfter = rest
	s, heap, gave = &Server{}, new(atomic.Uint64), new(atomic.Int32)
	heap.Store(100 << 20)
	s.settled.held = heap.Load
	s.settled.release = func() {
		gave.Add(1)
		heap.Store(100 << 20)
	}
	t.Cleanup(func() {
		s.settled.mu.Lock()
		if s.settled.due != nil {
			s.settled.due.Stop()
		}
		s.settled.mu.Unlock()
		settleAfter = was
	})
	return s, heap, gave
}

// readLong has s read a request of n bytes, as a route does.
func readLong(t *testing.T, s *Server, n int) {
	t.Helper()
	body := `{"model":"m","input":"` + strings.Repeat("a", n) + `"}`
	r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
	if b, ok := s.requestBody(httptest.NewRecorder(), r, provider.Responses); !ok || len(b) != len(body) {
		t.Fatalf("read %d bytes, %v, want %d", len(b), ok, len(body))
	}
}

// dueIn is whether s looks again, false when it doesn't.
func dueIn(s *Server) bool {
	s.settled.mu.Lock()
	defer s.settled.mu.Unlock()
	return s.settled.due != nil
}

// settleNow is what the timer does, with rest since the last long request.
func settleNow(s *Server, rest time.Duration) {
	s.settled.mu.Lock()
	if s.settled.due != nil {
		s.settled.due.Stop()
	}
	settleAfter = rest
	s.settled.mu.Unlock()
	s.settle()
}

// What long requests left is handed back while their answers still stream:
// nothing here waits for the last request to end.
func TestLongRequestsSettleWhileTheirAnswersStream(t *testing.T) {
	s, heap, gave := settling(t, time.Hour)
	s.inFlight.Add(1)
	readLong(t, s, longRequest)
	if !dueIn(s) {
		t.Fatal("no look comes after a long request")
	}
	heap.Add(settleWorth)
	s.settled.mu.Lock()
	settleAfter = 0
	s.settled.due.Reset(0)
	s.settled.mu.Unlock()
	for deadline := time.Now().Add(10 * time.Second); gave.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("what a long request left was never handed back")
		}
	}
	if dueIn(s) {
		t.Fatal("looks again though no long request came")
	}
}

// A short request leaves too little, and a heap that hardly grew has nothing
// worth a collection: neither is waited for twice.
func TestShortRequestsSettleNothing(t *testing.T) {
	s, heap, gave := settling(t, time.Hour)
	readLong(t, s, longRequest/2)
	if dueIn(s) {
		t.Fatal("a short request has memory handed back")
	}
	readLong(t, s, longRequest)
	heap.Add(settleWorth - 1)
	settleNow(s, 0)
	if n := gave.Load(); n != 0 || dueIn(s) {
		t.Fatalf("handed back %d times though the heap hardly grew", n)
	}
}

// What the heap has grown by is counted from the first long request on, over
// bursts that left too little each, and from its least.
func TestLongRequestsSettleWhatTheHeapGrewBy(t *testing.T) {
	s, heap, gave := settling(t, 0)
	burst := func(grows uint64) int32 {
		t.Helper()
		settleAfter = time.Hour
		readLong(t, s, longRequest)
		heap.Add(grows)
		settleNow(s, 0)
		return gave.Load()
	}
	if n := burst(settleWorth / 2); n != 0 {
		t.Fatal("handed back after the first half")
	}
	if n := burst(settleWorth / 2); n != 1 {
		t.Fatalf("handed back %d times after the second half, want 1", n)
	}
	heap.Store(40 << 20)
	s.settled.gave -= settleApart
	if n := burst(settleWorth); n != 2 {
		t.Fatalf("handed back %d times once the heap had been less, want 2", n)
	}
	s.settled.gave -= settleApart
	if n := burst(settleWorth / 2); n != 2 {
		t.Fatal("the heap left after a release isn't what the next is counted from")
	}
}

// Another long request puts it off, and memory is handed back once a minute
// at the most: what came within it is handed back at its end.
func TestLongRequestsSettleOnceAMinute(t *testing.T) {
	s, heap, gave := settling(t, time.Hour)
	readLong(t, s, longRequest)
	heap.Add(settleWorth)
	settleNow(s, time.Hour)
	if n := gave.Load(); n != 0 || !dueIn(s) {
		t.Fatalf("handed back %d times while long requests come, looks again: %v", n, dueIn(s))
	}
	settleNow(s, 0)
	if n := gave.Load(); n != 1 {
		t.Fatalf("handed back %d times after the last long request, want 1", n)
	}
	for range 3 {
		readLong(t, s, longRequest)
		heap.Add(settleWorth)
		s.settled.mu.Lock()
		wait := s.settled.wait(monoNow())
		s.settled.mu.Unlock()
		if wait <= settleApart/2 || wait > settleApart {
			t.Fatalf("waits %v within a minute of the last time, want about %v", wait, settleApart)
		}
		settleNow(s, 0)
	}
	if n := gave.Load(); n != 1 || !dueIn(s) {
		t.Fatalf("handed back %d times within a minute, want 1; looks again: %v", n, dueIn(s))
	}
	s.settled.mu.Lock()
	s.settled.gave -= settleApart
	s.settled.mu.Unlock()
	settleNow(s, 0)
	if n := gave.Load(); n != 2 {
		t.Fatalf("handed back %d times once the minute was over, want 2", n)
	}
}

// heapHeld counts what nothing holds any more with what is held, before a
// collection and after it, until the system has it back.
func TestHeapHeldCountsWhatNothingHolds(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	debug.SetGCPercent(-1) // nothing is collected or handed back by itself
	debug.FreeOSMemory()
	before := heapHeld()
	dead := make([]byte, 64<<20)
	dead[0] = 1
	runtime.KeepAlive(dead)
	if grown := heapHeld() - before; grown < 60<<20 || grown > 80<<20 {
		t.Fatalf("grew by %d MB with 64 MB made and let go", int64(grown)>>20)
	}
	runtime.GC()
	if kept := heapHeld() - before; kept < 60<<20 || kept > 80<<20 {
		t.Fatalf("%d MB more once 64 MB were collected and not handed back", int64(kept)>>20)
	}
	debug.FreeOSMemory()
	if after := heapHeld(); after > before+8<<20 {
		t.Fatalf("%d MB once they were handed back, %d before", after>>20, before>>20)
	}
}
