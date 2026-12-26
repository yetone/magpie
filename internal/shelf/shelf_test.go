package shelf

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

type page [32 << 10]byte

func (s *Of[T]) count() (held, spare int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.held), s.spare
}

// collect runs a collection and waits until s has heard of it.
func collect[T any](t *testing.T, s *Of[T], heard func() bool) {
	t.Helper()
	runtime.GC()
	for until := time.Now().Add(20 * time.Second); !heard(); time.Sleep(time.Millisecond) {
		if time.Now().After(until) {
			held, spare := s.count()
			t.Fatalf("the shelf didn't hear of the collection: %d held, %d spare", held, spare)
		}
	}
}

// What one goroutine puts back is there for another, on whichever processor
// it runs: a sync.Pool leaves it on the first one's.
func TestPutBackIsThereForAnyone(t *testing.T) {
	var made atomic.Int64
	s := Of[page]{New: func() *page { made.Add(1); return new(page) }}
	for range 200 {
		done := make(chan struct{})
		go func() {
			defer close(done)
			runtime.LockOSThread() // its own thread, so often another processor
			defer runtime.UnlockOSThread()
			s.Put(s.Get())
		}()
		<-done
	}
	if n := made.Load(); n != 1 {
		t.Fatalf("%d pages made for 200 takers one after another", n)
	}
}

// The last one put back is the next taken, and one taken is no one else's.
func TestTakenByOne(t *testing.T) {
	s := Of[page]{New: func() *page { return new(page) }}
	a, b := s.Get(), s.Get()
	if a == b {
		t.Fatal("one page for two takers")
	}
	s.Put(a)
	s.Put(b)
	if x, y := s.Get(), s.Get(); x != b || y != a {
		t.Fatal("not the last put back first")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 2000 {
				p := s.Get()
				for j := range 8 {
					p[j] = byte(i)
				}
				for j := range 8 {
					if p[j] != byte(i) {
						t.Error("another taker wrote into the page")
						return
					}
				}
				s.Put(p)
			}
		})
	}
	wg.Wait()
	if held, _ := s.count(); held > 8 {
		t.Fatalf("%d pages held for 8 takers", held)
	}
}

// What no one takes is let go of by the second collection, and what is in
// use from one to the next stays.
func TestUnusedLetGo(t *testing.T) {
	s := Of[page]{New: func() *page { return new(page) }}
	all := make([]*page, 5)
	for i := range all {
		all[i] = s.Get()
	}
	for _, p := range all {
		s.Put(p)
	}
	last := all[4]
	clear(all)
	collect(t, &s, func() bool { _, spare := s.count(); return spare == 5 })
	// two at a time since: three are spare
	a, b := s.Get(), s.Get()
	if a != last {
		t.Fatal("a collection lost what was just put back")
	}
	s.Put(b)
	s.Put(a)
	collect(t, &s, func() bool { held, _ := s.count(); return held == 2 })
	if p := s.Get(); p != a {
		t.Fatal("the one in use was let go of, not the spare ones")
	} else {
		s.Put(p)
	}
	gone := make(chan struct{})
	runtime.AddCleanup(a, func(c chan struct{}) { close(c) }, gone)
	a, b, last = nil, nil, nil
	collect(t, &s, func() bool { held, _ := s.count(); return held == 1 })
	collect(t, &s, func() bool { held, _ := s.count(); return held == 0 })
	s.mu.Lock()
	marked := s.marked
	s.mu.Unlock()
	if marked {
		t.Fatal("an empty shelf still waits for collections")
	}
	for until := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
		runtime.GC()
		select {
		case <-gone:
		default:
			if time.Now().After(until) {
				t.Fatal("a page the shelf let go of is still held")
			}
			continue
		}
		break
	}
	// and it starts again
	s.Put(s.Get())
	collect(t, &s, func() bool { _, spare := s.count(); return spare == 1 })
}

// The array under the shelf points at nothing it doesn't hold: what was
// taken, or let go of, isn't kept alive by the place it had.
func TestEmptyPlacesPointAtNothing(t *testing.T) {
	s := Of[page]{New: func() *page { return new(page) }}
	empty := func(after string, want int) {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.held) != want {
			t.Fatalf("after %s: %d held, want %d", after, len(s.held), want)
		}
		for i, p := range s.held[want:cap(s.held)] {
			if p != nil {
				t.Fatalf("after %s: place %d still points at a page", after, want+i)
			}
		}
	}
	for _, p := range []*page{s.Get(), s.Get(), s.Get(), s.Get(), s.Get()} {
		s.Put(p)
	}
	a, b := s.Get(), s.Get()
	empty("taking two", 3)
	s.Put(b)
	s.Put(a)
	s.mu.Lock()
	s.spare = 3
	s.mu.Unlock()
	s.collected()
	empty("a collection", 2)
}

// A taker and a giver allocate nothing while there is one to take.
func TestTakenForNothing(t *testing.T) {
	s := Of[page]{New: func() *page { return new(page) }}
	s.Put(s.Get())
	if n := testing.AllocsPerRun(1000, func() { s.Put(s.Get()) }); n != 0 {
		t.Fatalf("%v allocations", n)
	}
}

func BenchmarkGetPut(b *testing.B) {
	s := Of[page]{New: func() *page { return new(page) }}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			s.Put(s.Get())
		}
	})
}
