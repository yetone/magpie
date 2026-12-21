package gateway

import (
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// stampedFor is how long what a stamped keeps is used while the stamp
// stays the same: a list another magpie fetched, or an account another
// program signed in to, moves no stamp, and is seen this long after.
const stampedFor = time.Minute

// stamped keeps what is built from the providers' model lists, by key,
// until provider.StampNow moves or stampedFor has gone by. Each
// AutoVision (every agent's model list asks it, provider.Described) built
// every provider's list again, twice, and a probe of the gateway (info)
// the whole catalog to count it: 5.3 GB and 5.4 GB of a day's 36 GB of
// allocations (yg6888 on X, ~1 GB held). Concurrent misses for the same key
// under the same stamp coalesce onto one build (singleflight) so cache expiry
// does not start a thundering herd (#10997).
type stampedFlight[V any] struct {
	done     chan struct{}
	val      V
	panicked bool
	panicVal any
}

type stamped[K comparable, V any] struct {
	mu       sync.Mutex
	stamp    provider.Stamp
	at       time.Time
	of       map[K]V
	inflight map[K]*stampedFlight[V]
}

func (s *stamped[K, V]) get(k K, build func() V) V {
	st := provider.StampNow()
	s.mu.Lock()
	if s.stamp != st || time.Since(s.at) >= stampedFor {
		s.stamp, s.at, s.of, s.inflight = st, time.Now(), nil, nil
	}
	if v, ok := s.of[k]; ok {
		s.mu.Unlock()
		return v
	}
	if f, ok := s.inflight[k]; ok {
		s.mu.Unlock()
		<-f.done
		if f.panicked {
			panic(f.panicVal)
		}
		return f.val
	}
	f := &stampedFlight[V]{done: make(chan struct{})}
	if s.inflight == nil {
		s.inflight = map[K]*stampedFlight[V]{}
	}
	s.inflight[k] = f
	s.mu.Unlock()

	var v V
	completed := false
	defer func() {
		if !completed {
			r := recover()
			f.panicked, f.panicVal = true, r
			s.mu.Lock()
			if s.inflight[k] == f {
				delete(s.inflight, k)
			}
			s.mu.Unlock()
			close(f.done)
			panic(r)
		}
		f.val = v
		s.mu.Lock()
		// Expiry drops the flight even when the provider stamp is unchanged.
		if s.inflight[k] == f {
			if s.of == nil {
				s.of = map[K]V{}
			}
			s.of[k] = v
			delete(s.inflight, k)
		}
		s.mu.Unlock()
		close(f.done)
	}()

	// built from what is there after st was taken: never older than st
	v = build()
	completed = true
	return v
}
