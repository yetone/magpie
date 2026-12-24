package pii

import (
	"context"
	"math/rand/v2"
	"sync/atomic"
	"testing"
	"time"
)

// told says whether w was sent to, and takes what was sent.
func told(w *waiter) bool {
	select {
	case <-w.look:
		return true
	default:
		return false
	}
}

// firstOf is who takes the turn next of ws, as the rule says it: the least
// left of those whose answer waits, the first to come of those with as
// little; one already answered only with none of those and no turn held.
func firstOf(ws []*waiter, held int) *waiter {
	var first *waiter
	for _, w := range ws {
		if w.after && held > 0 {
			continue
		}
		if first == nil || first.after && !w.after ||
			first.after == w.after && (w.left < first.left || w.left == first.left && w.seq < first.seq) {
			first = w
		}
	}
	return first
}

// Whatever comes, goes, takes or gives back the turn, the one the rule
// names is first, and only the one that became it and the one that was are
// woken: a request that stays behind sleeps on.
func TestQueueWakesOnlyWhoseTurnChanged(t *testing.T) {
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 11))
		var q queue
		var ws []*waiter
		held := 0
		for step := range 400 {
			was := firstOf(ws, held)
			switch op := r.IntN(6); {
			case op < 2 || len(ws) == 0:
				ws = append(ws, q.add(r.IntN(6), r.IntN(2) == 0))
			case op < 4:
				i := r.IntN(len(ws))
				w := ws[i]
				ws = append(ws[:i], ws[i+1:]...)
				q.remove(w)
			case op == 4 || held == 0:
				held++
				q.hold(1)
			default:
				held--
				q.hold(-1)
			}
			first := firstOf(ws, held)
			for _, w := range ws {
				if got := q.next(w); got != (w == first) {
					t.Fatalf("seed %d, step %d: next(%+v) = %v, %d held", seed, step, *w, got, held)
				}
				if got, want := told(w), was != first && (w == was || w == first); got != want {
					t.Fatalf("seed %d, step %d: %+v told %v, want %v", seed, step, *w, got, want)
				}
			}
		}
	}
}

// One told twice before it looked finds how things are when it looks, and
// telling it never waits for it.
func TestQueueToldTwiceBeforeItLooks(t *testing.T) {
	var q queue
	long := q.add(9, false)
	for range 5 {
		q.remove(q.add(1, false))
	}
	if !told(long) || told(long) {
		t.Fatal("want one look waiting, whatever happened before it")
	}
	if !q.next(long) {
		t.Fatal("the only one in the queue isn't first")
	}
}

// With the turn taken, thirty requests wait and one with less to read
// comes: it is the one that takes the turn, then the others by what they
// have left, each once.
func TestTurnGoesDownTheQueue(t *testing.T) {
	const n = 30
	b := &backend{turn: make(chan struct{}, 1), waiting: new(atomic.Int32)}
	if !b.takeTurn(context.Background(), 1, false, nil) {
		t.Fatal("a free turn wasn't taken")
	}
	order := make(chan int, n)
	wait := func(left int, after bool) {
		go func() {
			if b.takeTurn(context.Background(), left, after, nil) {
				order <- left
				b.give(after)
			}
		}()
	}
	// the ones answered already have the least left, and go last
	for i := range n / 2 {
		wait(1000-i, false)
		wait(100-i, true)
	}
	waitFor(t, "every request in the queue", func() bool {
		b.queue.mu.Lock()
		defer b.queue.mu.Unlock()
		return len(b.queue.waiters) == n
	})
	b.give(false)
	last := 0
	for i := range n {
		select {
		case left := <-order:
			if i == n/2 {
				last = 0
			}
			if after := left < 500; after != (i >= n/2) || left <= last {
				t.Fatalf("turn %d went to the request with %d left, after %d", i, left, last)
			}
			last = left
		case <-time.After(10 * time.Second):
			t.Fatalf("nobody took turn %d", i)
		}
	}
	waitFor(t, "the queue empty", func() bool { return b.waiting.Load() == 0 && len(b.turn) == 0 })
	if b.queue.first != nil || b.queue.held != 0 || len(b.queue.waiters) != 0 {
		t.Fatalf("left behind: first %v, %d held, %d waiting", b.queue.first, b.queue.held, len(b.queue.waiters))
	}
}

// BenchmarkQueueTurnTaken is a request coming, taking the turn and giving
// it back while thirty others wait.
func BenchmarkQueueTurnTaken(b *testing.B) {
	be := &backend{turn: make(chan struct{}, 1), waiting: new(atomic.Int32)}
	be.turn <- struct{}{} // never free: nobody leaves the queue
	ctx, stop := context.WithCancel(context.Background())
	for i := range 30 {
		go be.takeTurn(ctx, 100+i, i%2 == 0, nil)
	}
	for be.waiting.Load() != 30 {
		time.Sleep(time.Millisecond)
	}
	b.ReportAllocs()
	for b.Loop() {
		w := be.queue.add(1, false)
		be.queue.hold(1)
		be.queue.remove(w)
		be.queue.hold(-1)
	}
	stop()
	for be.waiting.Load() != 0 {
		time.Sleep(time.Millisecond)
	}
}
