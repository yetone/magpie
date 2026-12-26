package usage

import (
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// The first start after an upgrade that keys the requests cache anew reads
// every session file again, four at a time, and the largest are the live
// ones, next to each other: four of them unpacked at once were ~130 MB of
// the ~420 it peaked at (#2278). One of them is read at a time.
func TestLargeSourcesReadOneAtATime(t *testing.T) {
	var sources []*sessions.CallSource
	for i := range 6 {
		sources = append(sources, &sessions.CallSource{Path: strconv.Itoa(i), Size: bigSource})
	}
	var in, most atomic.Int32
	second := make(chan struct{}, len(sources))
	read := prefetchEach(sources, func(sessions.CallSource) bool { return true }, func() func(sessions.CallSource) string {
		return func(s sessions.CallSource) string {
			defer in.Add(-1)
			if n := in.Add(1); n > most.Load() {
				if most.Store(n); n > 1 {
					second <- struct{}{}
				}
			}
			select { // room for another to come in beside this one
			case <-second:
			case <-time.After(50 * time.Millisecond):
			}
			return s.Path
		}
	})
	for i := range sources {
		if got := read(i); got != sources[i].Path {
			t.Fatalf("source %d read as %q", i, got)
		}
	}
	if n := most.Load(); n != 1 {
		t.Fatalf("%d large files read at once", n)
	}
}

// A small file doesn't wait for a large one that is being read.
func TestSmallSourcesReadBesideALargeOne(t *testing.T) {
	sources := []*sessions.CallSource{{Path: "large", Size: bigSource}, {Path: "a", Size: bigSource - 1}, {Path: "b", Size: 1}}
	small := make(chan struct{}, len(sources))
	read := prefetchEach(sources, func(sessions.CallSource) bool { return true }, func() func(sessions.CallSource) bool {
		return func(s sessions.CallSource) bool {
			if s.Path != "large" {
				small <- struct{}{}
				return true
			}
			for range 2 {
				select {
				case <-small:
				case <-time.After(20 * time.Second):
					return false
				}
			}
			return true
		}
	})
	for i := range sources {
		if !read(i) {
			t.Fatal("the small files waited for the large one")
		}
	}
}
