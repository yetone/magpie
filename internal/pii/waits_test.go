package pii

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/redact"
)

// What a request waits for is what it adds that the model can read in
// its time: not what it sent before, not an earlier request's backlog,
// and not the reading that goes on for the requests after it (MoChou on
// Discord, 12-19: AstrLink Guard on a 4-core CPU, requests of 230 to 480
// texts, masking's wait 2s at the median and up to 15s).

// filler is a text of about n bytes, starting with head.
func filler(head string, n int) string {
	return head + " " + strings.Repeat("words go here ", max(0, n-len(head))/14)
}

// varied is a text of about n bytes, starting with head, no two of its
// pieces alike, as a tool's output isn't.
func varied(head string, n int) string {
	var b strings.Builder
	b.WriteString(head)
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, " line %d of the output", i)
	}
	return b.String()
}

// sent marks texts as sent without the model's reading, as a request
// that stopped waiting at once does: the backlog of the requests after.
func sent(t *testing.T, r *fakeReader, texts []string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.find(ctx, texts); err == nil {
		t.Fatal("a request that stopped waiting at once had every text read")
	}
	if n, _ := r.bytes(); n != 0 {
		t.Fatalf("a request that stopped waiting at once read %d bytes", n)
	}
}

// chunksWith is how many of the chunks the model read hold s, of the
// first upTo (all, -1).
func (r *fakeReader) chunksWith(s string, upTo int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for i, c := range r.asked {
		if upTo >= 0 && i >= upTo {
			break
		}
		if strings.Contains(c, s) {
			n++
		}
	}
	return n
}

// lastWith is the index of the last chunk the model read that holds s.
func (r *fakeReader) lastWith(s string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.asked) - 1; i >= 0; i-- {
		if strings.Contains(r.asked[i], s) {
			return i
		}
	}
	return -1
}

// waitUntil waits for ok, failing the test after a while.
func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited 20s for %s", what)
		}
	}
}

// settled waits for texts to be read, and the read on them to end.
func settled(t *testing.T, r *fakeReader, texts []string) {
	t.Helper()
	waitUntil(t, "the texts to be read", func() bool { _, miss := r.known(texts, nil); return len(miss) == 0 })
	r.turn <- struct{}{}
	<-r.turn
}

type findResult struct {
	got [][]redact.Found
	err error
	// left is the time the request's bound had left when it was
	// answered
	left time.Duration
}

// readAsync is r.find(ctx, texts) on a goroutine of its own.
func readAsync(r *fakeReader, ctx context.Context, texts []string) <-chan findResult {
	ch := make(chan findResult, 1)
	go func() {
		got, err := r.find(ctx, texts)
		var left time.Duration
		if d, ok := ctx.Deadline(); ok {
			left = time.Until(d)
		}
		ch <- findResult{got, err, left}
	}()
	return ch
}

// await is find's result, failing the test (and opening gate) if it
// doesn't come while what it waits for holds the model.
func await(t *testing.T, ch <-chan findResult, gate chan struct{}, what string) findResult {
	t.Helper()
	select {
	case res := <-ch:
		return res
	case <-time.After(10 * time.Second):
		close(gate)
		t.Fatalf("the request waited for %s", what)
		return findResult{}
	}
}

// A request sent again whole (an agent's next turn, a retry) has nothing
// for the model to read: what it found in each of 400 texts is kept.
func TestResentRequestReadsNothingAgain(t *testing.T) {
	r := newReader(t, guardChunk)
	var texts []string
	for i := range 400 {
		texts = append(texts, filler(fmt.Sprintf("Alice turn %d", i), 50+i*37%2000))
	}
	if _, err := r.find(context.Background(), texts); err != nil {
		t.Fatal(err)
	}
	first, reads := r.bytes()
	for _, ctx := range []context.Context{context.Background(), Bounded(context.Background())} {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		got, err := r.find(ctx, texts)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if n, m := r.bytes(); n != first || m != reads {
			t.Fatalf("sent again, the model read %d more bytes in %d more reads", n-first, m-reads)
		}
		if len(got) != len(texts) || len(got[399]) != 1 {
			t.Fatalf("sent again, %d answers, the last with %v", len(got), got[399])
		}
	}
}

// A request already answered, reading an earlier request's backlog for
// the requests after it, goes after a request whose answer waits for
// what it adds, even with less left to read than that one. Before, the
// one with less left went first: an answered request with 6 KB of
// backlog left read all of it while a request with 12 KB of its own
// waited, a chunk at a time.
func TestAnsweredReadGoesAfterAWaitingRequest(t *testing.T) {
	r := newReader(t, guardChunk)
	var olds []string
	for i := range 3 {
		olds = append(olds, filler(fmt.Sprintf("old %d", i), 3000))
	}
	sent(t, r, olds)
	// the first chunk of the backlog read waits for gate
	gate := make(chan struct{})
	var gated atomic.Bool
	r.during = func(n int) {
		r.mu.Lock()
		c := r.asked[n-1]
		r.mu.Unlock()
		if strings.Contains(c, "old ") && gated.CompareAndSwap(false, true) {
			<-gate
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	a := readAsync(r, ctx, append(copyOf(olds), "Alice in A's turn"))
	waitUntil(t, "the backlog's read", gated.Load)
	var bs []string
	for i := range 4 {
		bs = append(bs, filler(fmt.Sprintf("Alice in B %d", i), 3000))
	}
	b := readAsync(r, ctx, bs)
	waitUntil(t, "B to wait for the model", func() bool { return r.waiting.Load() > 0 })
	close(gate)
	res := await(t, b, make(chan struct{}), "the backlog")
	if res.err != nil {
		t.Fatal(res.err)
	}
	for i, fs := range res.got {
		if len(fs) != 1 {
			t.Fatalf("B's text %d: %v", i, fs)
		}
	}
	if n := r.chunksWith("old ", r.lastWith("Alice in B")); n != 1 {
		t.Fatalf("%d chunks of the backlog were read before B's last; only the one being read when B came may be", n)
	}
	if res := <-a; !errors.Is(res.err, afterSent) {
		t.Fatalf("A's answer: %v", res.err)
	}
	settled(t, r, olds)
}

func copyOf(s []string) []string { return append([]string(nil), s...) }

// A request with nothing of its own left to read, only what an earlier
// request sent unread, is answered without waiting for the turn. Before,
// it waited for whatever chunk another request was reading, a second or
// more on a CPU, to answer at once after it.
func TestBacklogOnlyRequestDoesntWaitForTheTurn(t *testing.T) {
	r := newReader(t, guardChunk)
	var olds []string
	for i := range 3 {
		olds = append(olds, filler(fmt.Sprintf("old %d", i), 3000))
	}
	sent(t, r, olds)
	// another request's chunk holds the turn until gate
	gate := make(chan struct{})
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
	defer cancel()
	x := readAsync(r, ctx, []string{filler("Alice in X", 3000)})
	waitUntil(t, "X's read", gated.Load)
	res := await(t, readAsync(r, ctx, olds), gate, "another request's chunk")
	var p *Partial
	if !errors.As(res.err, &p) || !errors.Is(res.err, afterSent) || p.Missing != len(olds) {
		t.Fatalf("the answer: %v", res.err)
	}
	if len(res.got) != len(olds) {
		t.Fatalf("%d answers for %d texts", len(res.got), len(olds))
	}
	close(gate)
	if res := <-x; res.err != nil {
		t.Fatal(res.err)
	}
	// and the backlog is read after it
	settled(t, r, olds)
}

// A Bounded request (masking's default) is answered once what it adds
// is read, and reads its share of the backlog after its answer. Before,
// it read that share first, a chunk (a second on a 4-core CPU) on every
// request with a backlog, for text that goes as it went (redact's
// sentSpans).
func TestBoundedAnswersBeforeItsBacklog(t *testing.T) {
	r := newReader(t, guardChunk)
	var olds []string
	for i := range 3 {
		olds = append(olds, filler(fmt.Sprintf("old %d", i), 3000))
	}
	sent(t, r, olds)
	gate := make(chan struct{})
	var closed atomic.Bool
	r.during = func(n int) {
		r.mu.Lock()
		c := r.asked[n-1]
		r.mu.Unlock()
		if strings.Contains(c, "old ") && !closed.Load() {
			<-gate
		}
	}
	ctx, cancel := context.WithTimeout(Bounded(context.Background()), time.Minute)
	defer cancel()
	texts := append(copyOf(olds), "Alice in Z's turn")
	res := await(t, readAsync(r, ctx, texts), gate, "its share of the backlog")
	if res.err != nil {
		t.Fatal(res.err)
	}
	if last := res.got[len(res.got)-1]; len(last) != 1 {
		t.Fatalf("what the request added wasn't read: %v", last)
	}
	closed.Store(true)
	close(gate)
	// its share, after the answer: backlogCap of it
	waitUntil(t, "the backlog's share", func() bool { return r.chunksWith("old ", -1) >= 2 })
	r.turn <- struct{}{}
	<-r.turn
	if n := r.chunksWith("old ", -1); n > 2 {
		t.Fatalf("a Bounded request read %d chunks of the backlog", n)
	}
}

// A request isn't held for text of its own the model won't read before
// the request's bound, at the speed it reads at: it goes with the rules'
// masking of that text, as at the bound, but at once, and the model
// reads it after. What there is time for is still read first. Before,
// a request waited out its bound (masking's 2s, or the 15s of a model
// the user turned on) for a long text it was always going to send
// without the model's finds.
func TestRequestDoesntWaitForTextItHasNoTimeFor(t *testing.T) {
	r := newReader(t, guardChunk)
	// the model reads 3 KB in no less than a second: 3 KB a second at most
	var slow atomic.Bool
	slow.Store(true)
	gate := make(chan struct{})
	var opened atomic.Bool
	r.during = func(n int) {
		if slow.Load() {
			time.Sleep(time.Second)
			return
		}
		r.mu.Lock()
		c := r.asked[n-1]
		r.mu.Unlock()
		if strings.Contains(c, "big ") && !opened.Load() {
			<-gate
		}
	}
	if _, err := r.find(context.Background(), []string{filler("warm", 3000)}); err != nil {
		t.Fatal(err)
	}
	slow.Store(false)
	// 100 KB: 33s at that speed, past the request's 10s even 1.5 times
	// as fast; read in a second or two once the model is fast again
	big := varied("big", 100<<10)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	texts := []string{"Alice wrote a line", big}
	res := await(t, readAsync(r, ctx, texts), gate, "a text it had no time for")
	opened.Store(true)
	close(gate)
	if res.left <= 0 {
		t.Fatal("the request waited out its bound")
	}
	var p *Partial
	if !errors.As(res.err, &p) || p.Missing != 1 || !errors.Is(res.err, context.DeadlineExceeded) {
		t.Fatalf("the answer: %v", res.err)
	}
	if len(res.got) != 2 || len(res.got[0]) != 1 || res.got[1] != nil {
		t.Fatalf("the answers: %v", res.got)
	}
	// read after the request, to its bound
	r.readers.Wait()
	if _, miss := r.known([]string{big}, nil); len(miss) != 0 {
		t.Fatal("the text wasn't read after the request")
	}
}
