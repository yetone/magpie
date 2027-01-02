package gateway

import (
	"bytes"
	"compress/gzip"
	"io"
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
		settleAfter = was
		s.settled.mu.Unlock()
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
	was := settleAfter
	settleAfter = rest
	s.settled.mu.Unlock()
	s.settle()
	s.settled.mu.Lock()
	settleAfter = was // a look armed from here on doesn't run by itself
	s.settled.mu.Unlock()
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
	if spoke := s.longWaits(longRequest - 1); s.settled.waits != 0 {
		t.Fatalf("%d bytes are waited for with a short request held", s.settled.waits)
	} else if spoke(); s.settled.waits != 0 {
		t.Fatalf("%d bytes are waited for once a short request is over", s.settled.waits)
	}
	readLong(t, s, longRequest)
	heap.Add(settleWorth - 1)
	settleNow(s, 0)
	if n := gave.Load(); n != 0 || dueIn(s) {
		t.Fatalf("handed back %d times though the heap hardly grew", n)
	}
}

// heapGrows is a body that takes the heap up as it is read.
type heapGrows struct {
	io.Reader
	heap *atomic.Uint64
	by   uint64
}

func (r *heapGrows) Read(p []byte) (int, error) {
	r.heap.Add(r.by)
	r.by = 0
	return r.Reader.Read(p)
}

// What reading long requests took counts as grown, the first one's too: the
// heap is looked at before the body is read, whether its length is known, it
// says none or it came compressed. Three of 4 MB are enough, at the 10 MB each
// takes, and one alone is not: it would spend the minute others may need.
func TestLongRequestsSettleTheirOwnBodies(t *testing.T) {
	plain := []byte(`{"model":"m","input":"` + strings.Repeat("a", longRequest) + `"}`)
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	z.Write(plain)
	z.Close()
	for _, c := range []struct {
		name, coding string
		body         []byte
		says         bool
	}{
		{"its length said", "", plain, true},
		{"no length said", "", plain, false},
		{"compressed", "gzip", packed.Bytes(), true},
	} {
		s, heap, gave := settling(t, time.Hour)
		for i := range 3 {
			r := httptest.NewRequest("POST", "/v1/responses", &heapGrows{bytes.NewReader(c.body), heap, 10 << 20})
			if r.ContentLength = -1; c.says {
				r.ContentLength = int64(len(c.body))
			}
			if c.coding != "" {
				r.Header.Set("Content-Encoding", c.coding)
			}
			if b, ok := s.requestBody(httptest.NewRecorder(), r, provider.Responses); !ok || len(b) != len(plain) {
				t.Fatalf("%s: read %d bytes, %v, want %d", c.name, len(b), ok, len(plain))
			}
			if i > 0 {
				continue
			}
			settleNow(s, 0)
			if n := gave.Load(); n != 0 {
				t.Errorf("%s: handed back after one request", c.name)
			}
		}
		if s.settled.base != 100<<20 {
			t.Errorf("%s: counts from %d MB, want the 100 there were before", c.name, s.settled.base>>20)
		}
		settleNow(s, 0)
		if n := gave.Load(); n != 1 {
			t.Errorf("%s: handed back %d times, want once: what reading them took isn't counted", c.name, n)
		}
	}
}

// A long request has the heap looked at before it is read, unless a look is to
// come already, and a short one not at all.
func TestLongRequestsLookAtTheHeapOnce(t *testing.T) {
	s, heap, _ := settling(t, time.Hour)
	looks := 0
	s.settled.held = func() uint64 { looks++; return heap.Load() }
	readLong(t, s, longRequest/2)
	if looks != 0 {
		t.Fatalf("a short request had the heap looked at %d times", looks)
	}
	for range 3 {
		readLong(t, s, longRequest)
	}
	if looks != 1 {
		t.Fatalf("three long requests had the heap looked at %d times, want once", looks)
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
		was := settleAfter
		settleAfter = 0 // the minute alone
		wait := s.settled.wait(monoNow())
		settleAfter = was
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

// Until a long request's reply speaks, the request is held, to be asked with
// again: a look that would find little else waits for the reply, as it may
// hand back once a minute only.
func TestLongRequestsSettleOnceTheirRepliesSpeak(t *testing.T) {
	s, heap, gave := settling(t, time.Hour)
	readLong(t, s, 8<<20)
	first, second := s.longWaits(8<<20), s.longWaits(8<<20)
	heap.Add(50 << 20)
	look := func(held string) {
		t.Helper()
		settleNow(s, 0)
		if gave.Load() != 1 || dueIn(s) {
			t.Fatalf("handed back %d times with %s held, want 1, and looks again: %v", gave.Load(), held, dueIn(s))
		}
		settleAfter = time.Hour
	}
	look("both") // what reading them took
	heap.Add(50 << 20)
	first()
	if !dueIn(s) {
		t.Fatal("no look once a reply spoke")
	}
	look("one")
	first() // over, after it spoke
	if dueIn(s) {
		t.Fatal("looks again as a reply that has spoken is over")
	}
	second()
	if settleNow(s, 0); gave.Load() != 2 {
		t.Fatalf("handed back %d times once every reply had spoken, want 2", gave.Load())
	}
}

// Memory handed back with a long request held is handed back once more when
// its reply has spoken, not a minute later: a collection that came late has the
// first look find enough to hand back beside it. Twice is all a minute has.
func TestLongRequestsSettleAgainOnceTheHeldOneSpeaks(t *testing.T) {
	s, heap, gave := settling(t, time.Hour)
	const held = 40 << 20
	s.settled.release = func() {
		gave.Add(1)
		heap.Store(100<<20 + held)
	}
	waits := func() time.Duration {
		s.settled.mu.Lock()
		defer s.settled.mu.Unlock()
		return s.settled.wait(monoNow())
	}
	for minute := range int32(2) {
		s.settled.mu.Lock()
		settleAfter = time.Hour // only when the test says so
		s.settled.mu.Unlock()
		readLong(t, s, held)
		spoke := s.longWaits(held)
		heap.Store(100<<20 + held + settleWorth)
		if settleNow(s, 0); gave.Load() != 3*minute+1 {
			t.Fatalf("handed back %d times beside one held, want %d", gave.Load(), 3*minute+1)
		}
		settleAfter = time.Second
		next := s.longWaits(longRequest) // held at the second one
		spoke()
		if wait := waits(); !dueIn(s) || wait > settleAfter {
			t.Fatalf("looks again: %v, in %v", dueIn(s), wait)
		}
		s.longLet(held, 0)
		if s.settled.base != 100<<20 {
			t.Fatalf("counts from %d KB, with what it let go of", s.settled.base>>10)
		}
		if settleNow(s, 0); gave.Load() != 3*minute+2 {
			t.Fatalf("handed back %d times once it had spoken, want %d", gave.Load(), 3*minute+2)
		}
		next()
		if wait := waits(); !dueIn(s) || wait <= settleApart/2 {
			t.Fatalf("looks a third time: %v, in %v", dueIn(s), wait)
		}
		// what it left, a minute on
		s.settled.mu.Lock()
		s.settled.gave -= settleApart
		s.settled.mu.Unlock()
		heap.Store(100<<20 + held + settleWorth)
		if settleNow(s, 0); gave.Load() != 3*minute+3 {
			t.Fatalf("handed back %d times a minute on, want %d", gave.Load(), 3*minute+3)
		}
		s.settled.mu.Lock()
		s.settled.gave -= settleApart
		s.settled.base = 100 << 20
		s.settled.mu.Unlock()
	}
}

// The second time is for the held requests themselves, a few MB each: it is
// worth less than the first, and waits until most of them have been let go of.
func TestLongRequestsSettleTheHeldOnesThemselves(t *testing.T) {
	s, heap, gave := settling(t, time.Hour)
	const each = 4 << 20
	spoke := make([]func(), 5)
	heap.Store(uint64(100<<20 + len(spoke)*each)) // read at the same time
	for i := range spoke {
		readLong(t, s, each)
		spoke[i] = s.longWaits(each)
	}
	held := uint64(100<<20 + len(spoke)*each)
	s.settled.release = func() { gave.Add(1); heap.Store(held) }
	heap.Store(held + settleWorth)
	if settleNow(s, 0); gave.Load() != 1 {
		t.Fatalf("handed back %d times with all held, want 1", gave.Load())
	}
	for i, f := range spoke {
		f()
		s.longLet(each, 0)
		want := int32(1)
		if i == len(spoke)-1 {
			want = 2
		}
		if settleNow(s, 0); gave.Load() != want {
			t.Fatalf("handed back %d times once %d of %d had spoken, want %d", gave.Load(), i+1, len(spoke), want)
		}
	}
}

// What the requests held left is let be while it is little.
func TestLongRequestsSettleLeavesLittle(t *testing.T) {
	s, heap, gave := settling(t, time.Hour)
	for _, left := range []int{settleLeft - 1, settleLeft} {
		readLong(t, s, left)
		f := s.longWaits(left)
		n := gave.Load()
		s.settled.release = func() { gave.Add(1); heap.Store(uint64(100<<20 + left)) }
		heap.Store(100<<20 + settleWorth)
		settleNow(s, 0)
		f()
		s.longLet(left, 0)
		settleNow(s, 0)
		want := n + 1
		if left >= settleLeft {
			want++
		}
		if gave.Load() != want {
			t.Fatalf("handed back %d times with %d KB left, want %d", gave.Load()-n, left>>10, want-n)
		}
		s.settled.mu.Lock()
		s.settled.gave, s.settled.again, s.settled.base = s.settled.gave-settleApart, false, 100<<20
		s.settled.mu.Unlock()
	}
}

// A request held for its reply keeps nobody else's memory from being handed
// back.
func TestLongRequestsSettleBesideOneHeld(t *testing.T) {
	s, heap, gave := settling(t, time.Hour)
	defer s.longWaits(4 << 20)()
	readLong(t, s, 4<<20)
	for n := range int32(2) {
		heap.Add(100 << 20)
		if settleNow(s, 0); gave.Load() != n+1 {
			t.Fatalf("handed back %d times, want %d", gave.Load(), n+1)
		}
	}
}
