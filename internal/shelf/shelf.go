// Package shelf keeps used buffers for whoever needs one next. It is
// sync.Pool with one shelf for every processor instead of one each: what a
// request puts back on one processor is there for a request on another.
//
// A sync.Pool keeps a processor's last buffer where only that processor
// finds it, and forgets what no one took for two collections. The gateway's
// requests run a few at a time on a dozen processors and its small heap is
// collected every few megabytes, so a buffer was nearly always on another
// processor's shelf until it was forgotten: the 32 KiB pages replies are held
// in, made anew, were an eighth of all that short requests allocated.
//
// A shelf takes a lock, for a moment, on each Get and Put. It is for
// buffers of kilobytes taken a few times a request, not for small values
// taken in a loop.
package shelf

import (
	"runtime"
	"sync"
)

// Of is a shelf of *T. New makes one when none is there; the zero Of with
// New set is ready.
type Of[T any] struct {
	New func() *T

	mu sync.Mutex
	// held are the ones put back, the last on top; the next taker gets it
	held []*T
	// spare is the fewest held at any time since the last collection:
	// the bottom ones, which no one needed
	spare int
	// marked: a mark is out, and the next collection calls collected
	marked bool
}

// Get takes one off the shelf, or makes one. What it holds is what whoever
// put it back left in it.
func (s *Of[T]) Get() *T {
	s.mu.Lock()
	n := len(s.held)
	if n == 0 {
		s.mu.Unlock()
		return s.New()
	}
	x := s.held[n-1]
	s.held[n-1] = nil
	s.held = s.held[:n-1]
	s.spare = min(s.spare, n-1)
	s.mu.Unlock()
	return x
}

// Put gives x back. The caller holds on to nothing of it.
func (s *Of[T]) Put(x *T) {
	s.mu.Lock()
	s.held = append(s.held, x)
	s.mark()
	s.mu.Unlock()
}

// mark is dropped as soon as it is made, so the next collection finds it.
// It has a pointer in it: the runtime may never clean up after a small
// object without one, which shares its block.
type mark struct {
	_ *mark
	_ int
}

// mark has the next collection call collected. The caller holds mu.
func (s *Of[T]) mark() {
	if s.marked {
		return
	}
	s.marked = true
	runtime.AddCleanup(new(mark), func(s *Of[T]) { s.collected() }, s)
}

// collected lets go of the ones no one needed since the collection before
// this one. So a shelf no one uses is empty after two, as a sync.Pool is.
func (s *Of[T]) collected() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.marked = false
	if s.spare > 0 {
		n := copy(s.held, s.held[s.spare:])
		clear(s.held[n:])
		s.held = s.held[:n]
	}
	s.spare = len(s.held)
	if s.spare == 0 {
		s.held = nil
		return
	}
	s.mark()
}
