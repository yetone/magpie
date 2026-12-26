package gateway

import (
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// watchers counts the goroutines looking at a try: watch's and
// keepQueued's, begun at once before and by onceIn now.
func watchers() int {
	b := make([]byte, 1<<20)
	for {
		n := runtime.Stack(b, true)
		if n < len(b) {
			b = b[:n]
			break
		}
		b = make([]byte, 2*len(b))
	}
	n := 0
	for _, g := range strings.Split(string(b), "\n\n") {
		if strings.Contains(g, "holdWriter).watch") || strings.Contains(g, "holdWriter).keepQueued") || strings.Contains(g, "gateway.onceIn") {
			n++
		}
	}
	return n
}

// Most replies are over long before watchEvery, a try's first look: the
// wait for a slot, watch over the stream and its end made two goroutines
// for each, woken only to be told to go. A quick one makes none, and one
// that lasts has both.
func TestAQuickReplyStartsNoWatcher(t *testing.T) {
	w := watchEvery
	t.Cleanup(func() { watchEvery = w })
	held := func() *holdWriter {
		h := newHoldWriter(httptest.NewRecorder(), true)
		h.streams, h.alive = true, &keptAlive{proto: provider.Responses}
		h.firstWait, h.stop = time.Hour, func() {}
		return h
	}
	watchEvery = time.Hour
	was := watchers()
	h := held()
	queued, watched := h.keepQueued(), h.watch()
	if n := watchers() - was; n != 0 {
		t.Errorf("%d goroutines look at a try that has only begun", n)
	}
	if h.heard.IsZero() {
		t.Error("the time the vendor was asked isn't noted")
	}
	queued()
	watched()

	watchEvery = time.Millisecond
	h = held()
	queued, watched = h.keepQueued(), h.watch()
	for end := time.Now().Add(10 * time.Second); watchers()-was != 2; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d goroutines look at a try past its first look, want 2", watchers()-was)
		}
	}
	queued()
	watched()
	if n := watchers() - was; n != 0 {
		t.Errorf("%d goroutines still look at a try that is over", n)
	}
}

// The end of a watch is its end: what it runs has returned, or never
// begins, however close the two come. What comes after it writes to the
// agent's reply without looking for another.
func TestNothingOfOnceInRunsPastItsEnd(t *testing.T) {
	for i := range 3000 {
		var on, begun atomic.Int32
		end := onceIn(time.Duration(i%60)*time.Microsecond, func(done <-chan struct{}) {
			begun.Add(1)
			on.Add(1)
			<-done
			runtime.Gosched()
			on.Add(-1)
		})
		for range i % 7 {
			runtime.Gosched()
		}
		end()
		if on.Load() != 0 {
			t.Fatal("still running once ended")
		}
		n := begun.Load()
		if i%100 == 0 {
			time.Sleep(200 * time.Microsecond)
		}
		if begun.Load() != n || n > 1 {
			t.Fatal("began once ended, or twice")
		}
	}
}

// A first answer due before the first look is waited for no longer than
// asked: firstWait under watchEvery still lets the try go on time.
func TestFirstWaitUnderTheFirstLook(t *testing.T) {
	w := watchEvery
	watchEvery = time.Hour
	t.Cleanup(func() { watchEvery = w })
	h := newHoldWriter(httptest.NewRecorder(), true)
	stopped := make(chan struct{})
	h.firstWait, h.stop = 5*time.Millisecond, func() { close(stopped) }
	end := h.watch()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Error("a try past its first wait wasn't let go")
	}
	end()
	if !h.slow {
		t.Error("let go, but not said to be slow")
	}
}

// A first wait longer than the first look still counts from when the try
// began, not from that look. A busy machine may be late with one of them,
// not with each.
func TestFirstWaitCountsFromTheTry(t *testing.T) {
	w := watchEvery
	watchEvery = 200 * time.Millisecond
	t.Cleanup(func() { watchEvery = w })
	var took time.Duration
	for range 10 {
		h := newHoldWriter(httptest.NewRecorder(), true)
		stopped := make(chan struct{})
		h.firstWait, h.stop = 250*time.Millisecond, func() { close(stopped) }
		began := time.Now()
		end := h.watch()
		<-stopped
		took = time.Since(began)
		end()
		if took < h.firstWait {
			t.Fatalf("let go after %v of %v", took, h.firstWait)
		}
		if took < h.firstWait+watchEvery {
			return
		}
	}
	t.Errorf("let go after %v, each time a look later than its first wait", took)
}

// What a try's body takes to go up is added to its first wait: what of it
// went up since the try began, before the first look too, and nothing of
// the tries before it.
func TestFirstWaitAddsOnlyThisTrysSending(t *testing.T) {
	const wait, before, went = 5 * time.Millisecond, time.Hour, 200 * time.Millisecond
	h := newHoldWriter(httptest.NewRecorder(), true)
	stopped := make(chan struct{})
	h.firstWait, h.stop = wait, func() { close(stopped) }
	var asked atomic.Int32
	h.sending = func() time.Duration {
		if asked.Add(1) == 1 {
			return before
		}
		return before + went
	}
	began := time.Now()
	end := h.watch()
	select {
	case <-stopped:
		if took := time.Since(began); took < wait+went {
			t.Errorf("let go after %v, its body %v on its way", took, went)
		}
	case <-time.After(10 * time.Second):
		t.Error("the time the tries before it took to send was added too")
	}
	end()
}

// A stream's first look comes watchEvery after it began, not one later.
func TestTheFirstLookIsOnTime(t *testing.T) {
	k, w := keepHeldAfter, watchEvery
	keepHeldAfter, watchEvery = 0, 1500*time.Millisecond // as long is left for a busy machine
	t.Cleanup(func() { keepHeldAfter, watchEvery = k, w })
	var wg sync.WaitGroup
	for name, start := range map[string]func(h *holdWriter) func(){
		"watch": (*holdWriter).watch, "keepQueued": (*holdWriter).keepQueued,
	} {
		wg.Go(func() {
			h := newHoldWriter(httptest.NewRecorder(), true)
			h.streams, h.alive = true, &keptAlive{proto: provider.Responses}
			began := time.Now()
			end := start(h)
			sent := func() bool {
				h.mu.Lock()
				defer h.mu.Unlock()
				return h.alive.sent
			}
			for !sent() && time.Since(began) < 10*time.Second {
				time.Sleep(time.Millisecond)
			}
			at := time.Since(began)
			end()
			if at < watchEvery || at >= 2*watchEvery {
				t.Errorf("%s: the agent was first kept alive after %v, looked at each %v", name, at, watchEvery)
			}
		})
	}
	wg.Wait()
}
