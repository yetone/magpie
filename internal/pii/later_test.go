package pii

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
	"weak"

	"github.com/yetone/magpie/internal/redact"
)

// With 16 conversations going, magpie serve grew to 379 MB: a request
// answered before its backlog was read kept its whole body's texts, and
// its context's values, until the model came to them or its bound ended.

type bodyKey struct{}

// boundCtx is a request's context with a bound and no timer for it. The
// timer of a context.WithTimeout stays among the runtime's after its
// cancel, until a quarter of them are such or its time comes, and has the
// context with it: the bodies looked for here were kept by the test's own
// (#11517).
type boundCtx struct {
	context.Context
	until time.Time
}

func (c boundCtx) Deadline() (time.Time, bool) { return c.until, true }

// copyKept is a copy of s, and whether it is still in memory.
func copyKept(s string) (string, func() bool) {
	b := []byte(s)
	p := weak.Make(&b[0])
	return unsafe.String(&b[0], len(b)), func() bool { return p.Value() != nil }
}

// stillKept is how many of ks are, once only want are or 10s passed.
func stillKept(ks []func() bool, want int) int {
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		runtime.GC()
		n := 0
		for _, k := range ks {
			if k() {
				n++
			}
		}
		if n <= want || time.Now().After(deadline) {
			return n
		}
	}
}

// laterKept is how many texts are kept for readings after their answers.
func laterKept(r *fakeReader) int {
	r.cache.mu.Lock()
	defer r.cache.mu.Unlock()
	return len(r.backend.later)
}

// held starts a request that keeps the model's turn until gate closes.
func held(t *testing.T, r *fakeReader) (gate chan struct{}, x <-chan findResult) {
	t.Helper()
	gate = make(chan struct{})
	var gated atomic.Bool
	r.during = func(n int) {
		r.mu.Lock()
		c := r.asked[n-1]
		r.mu.Unlock()
		if strings.Contains(c, "Alice in X") && gated.CompareAndSwap(false, true) {
			<-gate
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	x = readAsync(r, ctx, []string{filler("Alice in X", 3000)})
	waitUntil(t, "X's read", gated.Load)
	return gate, x
}

// Requests answered while the model still has texts of theirs to read
// keep one copy of each of those between them, and nothing else: not the
// texts it has read, nor what their contexts hold (the request's body).
func TestAnsweredRequestsKeepOneCopyOfWhatIsUnread(t *testing.T) {
	for _, bounded := range []bool{false, true} {
		t.Run(fmt.Sprintf("bounded=%v", bounded), func(t *testing.T) {
			r := newReader(t, guardChunk)
			var olds []string
			for i := range 3 {
				olds = append(olds, filler(fmt.Sprintf("old %d", i), 3000))
			}
			sent(t, r, olds)
			known := filler("Alice read before", 3000)
			if _, err := r.find(context.Background(), []string{known}); err != nil {
				t.Fatal(err)
			}
			gate, x := held(t, r)

			var read, unread, bodies []func() bool
			const requests = 8
			for range requests {
				func() {
					var texts []string
					for i, s := range append([]string{known}, olds...) {
						c, kept := copyKept(s)
						texts = append(texts, c)
						if i == 0 {
							read = append(read, kept)
						} else {
							unread = append(unread, kept)
						}
					}
					body, kept := copyKept(known)
					bodies = append(bodies, kept)
					ctx := context.WithValue(context.Background(), bodyKey{}, body)
					if bounded {
						ctx = Bounded(ctx)
					}
					ctx = boundCtx{ctx, time.Now().Add(time.Minute)}
					res := await(t, readAsync(r, ctx, texts), gate, "the backlog")
					if len(res.got) != len(texts) || len(res.got[0]) != 1 {
						t.Fatalf("the answer: %v", res.got)
					}
					if !bounded && !errors.Is(res.err, afterSent) {
						t.Fatalf("the answer's error: %v", res.err)
					}
				}()
			}
			if n := stillKept(read, 0); n != 0 {
				t.Errorf("%d of %d requests keep a text the model has read", n, requests)
			}
			if n := stillKept(bodies, 0); n != 0 {
				t.Errorf("%d of %d requests keep their context's body", n, requests)
			}
			if n := stillKept(unread, len(olds)); n != len(olds) {
				t.Errorf("%d copies of the %d unread texts are kept", n, len(olds))
			}
			if n := laterKept(r); n != len(olds) {
				t.Errorf("%d texts are kept for later, not %d", n, len(olds))
			}

			// they are read all the same, and let go then
			close(gate)
			if res := <-x; res.err != nil {
				t.Fatal(res.err)
			}
			r.readers.Wait()
			settled(t, r, olds)
			if n := laterKept(r); n != 0 {
				t.Errorf("%d texts are kept after the last reading", n)
			}
			r.mu.Lock()
			r.asked = nil // the test's own
			r.mu.Unlock()
			if n := stillKept(unread, 0); n != 0 {
				t.Errorf("%d copies of the texts are kept after the last reading", n)
			}
		})
	}
}

// A reading that waits for its turn keeps what is left to read, not lists
// as long as its request's history: each held one of all the texts, one of
// their answers, and four of those left.
func TestWaitingReadingsKeepLittleForEachText(t *testing.T) {
	t.Run("the user's own model", func(t *testing.T) { waitingKeepLittle(t, false) })
	t.Run("the default one", func(t *testing.T) { waitingKeepLittle(t, true) })
}

func waitingKeepLittle(t *testing.T, lenient bool) {
	t.Helper()
	const requests, read, unread = 32, 4000, 1000
	r := newReader(t, guardChunk)
	var olds, texts []string
	for i := range unread {
		olds = append(olds, fmt.Sprintf("old text %d", i))
	}
	for i := range read {
		texts = append(texts, fmt.Sprintf("read before %d", i))
	}
	sent(t, r, olds)
	if _, err := r.find(context.Background(), texts); err != nil {
		t.Fatal(err)
	}
	texts = append(texts, olds...)
	gate, x := held(t, r)

	var m runtime.MemStats
	heap := func() int {
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int(m.HeapAlloc)
	}
	ask := func() {
		var ctx context.Context = boundCtx{context.Background(), time.Now().Add(time.Minute)}
		var want error = afterSent
		if lenient {
			ctx, want = Bounded(ctx), nil
		}
		if res := await(t, readAsync(r, ctx, texts), gate, "the backlog"); !errors.Is(res.err, want) {
			t.Fatalf("the answer's error: %v", res.err)
		}
	}
	ask() // the texts kept for all of them are the first's
	time.Sleep(50 * time.Millisecond)
	was := heap()
	for range requests {
		ask()
	}
	most, each := 30*unread, 0
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if each = (heap() - was) / requests; each <= most || time.Now().After(deadline) {
			break
		}
	}
	t.Logf("a waiting reading keeps %d bytes for %d texts of %d", each, unread, len(texts))
	if each > most {
		t.Errorf("more than %d", most)
	}
	if n := laterKept(r); n != unread {
		t.Errorf("%d texts are kept for later, not %d", n, unread)
	}

	close(gate)
	if res := <-x; res.err != nil {
		t.Fatal(res.err)
	}
	r.readers.Wait()
	settled(t, r, olds)
	if n := laterKept(r); n != 0 {
		t.Errorf("%d texts are kept after the last reading", n)
	}
}

// A reading that ends at its request's bound leaves the texts it waited
// for to the others: the one after it still reads them.
func TestReadingEndedAtItsBoundLeavesTheTextsToOthers(t *testing.T) {
	r := newReader(t, guardChunk)
	var olds []string
	for i := range 3 {
		olds = append(olds, filler(fmt.Sprintf("old %d", i), 3000))
	}
	sent(t, r, olds)
	gate, x := held(t, r)
	short, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	long, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, ctx := range []context.Context{short, long} {
		if res := await(t, readAsync(r, ctx, copyOf(olds)), gate, "the backlog"); !errors.Is(res.err, afterSent) {
			t.Fatalf("the answer: %v", res.err)
		}
	}
	waitUntil(t, "the short one's end", func() bool { return r.waiting.Load() == 1 })
	if n := laterKept(r); n != len(olds) {
		t.Fatalf("%d texts are kept for the other, not %d", n, len(olds))
	}
	close(gate)
	if res := <-x; res.err != nil {
		t.Fatal(res.err)
	}
	r.readers.Wait()
	settled(t, r, olds)
	if n := laterKept(r); n != 0 {
		t.Fatalf("%d texts are kept after the last reading", n)
	}
}

// The readings of one text after their requests' answers have the same one,
// kept until the last of them has read it or let go of it, and the room the
// list of them took goes with the last text.
func TestKeepLaterKeepsOneOfEachText(t *testing.T) {
	b := &backend{cache: newLRU(8)}
	texts := []string{"one", "two", "two"}
	_, x := b.known(texts, nil)
	_, y := b.known(texts, nil)
	own := slices.Clone(y)
	b.keepLater(x)
	b.keepLater(y)
	if x[0] != y[0] || x[1] != y[1] || y[1] != y[2] || own[0] == y[0] {
		t.Fatal("the second reading has texts of its own")
	}
	if len(b.later) != 2 || x[0].waiting != 2 || x[1].waiting != 4 {
		t.Fatalf("%d texts kept, for %d and %d readings", len(b.later), x[0].waiting, x[1].waiting)
	}

	b.cache.mu.Lock()
	b.cache.put(x[0].k, nil) // read
	b.cache.mu.Unlock()
	was := x
	if x = b.still(x, nil, nil); len(x) != 2 || x[0].s != "two" {
		t.Fatalf("%d texts are left of 3", len(x))
	}
	if was[2] != nil {
		t.Error("the list still holds a text it has no use for")
	}
	if len(b.later) != 2 || y[0].waiting != 1 {
		t.Errorf("%d texts kept, the one read for %d readings", len(b.later), y[0].waiting)
	}
	// a request's own list, for a partial answer, lets go of nothing
	out := make([][]redact.Found, len(texts))
	if left := b.still(own, nil, out); len(left) != 2 || y[0].waiting != 1 {
		t.Errorf("%d texts left, the one read is for %d readings", len(left), y[0].waiting)
	}
	b.letGo(x)
	if y = b.still(y, nil, nil); len(b.later) != 1 || y[0].waiting != 2 {
		t.Errorf("%d texts kept, for %d readings", len(b.later), y[0].waiting)
	}
	b.letGo(y)
	if b.later != nil {
		t.Errorf("the room for %d texts is kept with none left", len(b.later))
	}
}

// Two texts whose hashes start alike are each read, and each let go of.
func TestKeepLaterTellsTextsApartByTheWholeHash(t *testing.T) {
	b := &backend{cache: newLRU(8)}
	one, two := &unread{s: "one"}, &unread{s: "two"}
	one.k[31], two.k[31] = 1, 2
	x, y := []*unread{one}, []*unread{two}
	b.keepLater(x)
	b.keepLater(y)
	if x[0] != one || y[0] != two {
		t.Fatalf("the readings have %q and %q", x[0].s, y[0].s)
	}
	b.letGo(y)
	if len(b.later) != 1 || one.waiting != 1 || two.waiting != 0 {
		t.Errorf("%d texts kept, for %d and %d readings", len(b.later), one.waiting, two.waiting)
	}
	b.letGo(x)
	if b.later != nil {
		t.Errorf("%d texts are kept after the last reading", len(b.later))
	}
}

// What a Bounded request adds that there is no time for is read after its
// answer, all of it: only what was sent before it counts as its backlog.
func TestBoundedReadsAllItAddedAfterItsAnswer(t *testing.T) {
	r := newReader(t, guardChunk)
	var olds, adds []string
	for i := range 3 {
		olds = append(olds, filler(fmt.Sprintf("old %d", i), 3000))
	}
	for i := range 6 {
		adds = append(adds, filler(fmt.Sprintf("added %d", i), 3000))
	}
	sent(t, r, olds)
	r.speed.Store(math.Float64bits(100)) // three minutes for what it adds
	ctx, cancel := context.WithTimeout(Bounded(context.Background()), 10*time.Second)
	defer cancel()
	texts := append(copyOf(olds), adds...)
	var p *Partial
	if _, err := r.find(ctx, texts); !errors.As(err, &p) {
		t.Fatalf("a request with no time for what it adds: %v", err)
	}
	r.readers.Wait()
	if _, miss := r.known(adds, nil); len(miss) != 0 {
		t.Errorf("%d of the %d texts it added are unread", len(miss), len(adds))
	}
}
