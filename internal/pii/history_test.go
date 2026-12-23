package pii

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/redact"
)

// longChat is an agent's conversation of n texts of ~500 bytes, none of
// them the same.
func longChat(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("turn %d: ", i) + strings.Repeat("read the file and say what it does. ", 14)
	}
	return out
}

// quietReader is a backend whose model finds nothing, at once.
func quietReader(t testing.TB) *backend {
	r := newReader(t, 8<<10)
	r.backend.classify = func(texts []string) ([][]redact.Found, error) { return make([][]redact.Found, len(texts)), nil }
	return r.backend
}

// A model reading a long history a chunk at a time looks at what is left
// between chunks. It hashed all of it again each time, into a new set and
// new lists, and grew each chunk a text at a time. They are hashed once,
// the set and the lists are used again, and a chunk is made at its length:
// 57 KB of garbage a text of 500 bytes became ~3.
func TestHistoryReadInPlace(t *testing.T) {
	b := quietReader(t)
	texts := longChat(2000)
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	if _, err := b.find(context.Background(), texts); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&m1)
	if n := (m1.TotalAlloc - m0.TotalAlloc) / uint64(len(texts)); n > 6000 {
		t.Fatalf("reading a history allocated %d bytes a text", n)
	}
	if _, miss := b.known(texts, nil); len(miss) != 0 {
		t.Fatalf("%d texts left unread", len(miss))
	}
}

// missing hashes every piece of what is unread, the ones it doesn't ask
// for too: the reader's goroutine and the caller that stops waiting for
// it both look at them after that, and neither may write one.
func TestMissingHashesEveryPiece(t *testing.T) {
	b := quietReader(t)
	long := strings.Join(longChat(100), "\n")
	texts := []string{long, "short", long + " and one more", ""}
	_, miss := b.known(texts, nil)
	if len(miss) != len(texts) {
		t.Fatalf("%d texts unread, want %d", len(miss), len(texts))
	}
	units := b.missing(texts, miss, nil, map[[32]byte]bool{}, nil)
	pieces := 0
	for _, u := range miss {
		if u.k != textSum(texts[u.i]) {
			t.Errorf("text %d has another text's hash", u.i)
		}
		for _, p := range u.ps {
			pieces++
			if !p.summed || p.k != textSum(texts[u.i][p.at:p.end]) {
				t.Errorf("text %d: the piece at %d isn't hashed", u.i, p.at)
			}
		}
	}
	if pieces < 12 {
		t.Fatalf("only %d pieces: the long texts are not long", pieces)
	}
	for _, u := range units {
		if u.k != textSum(u.s) {
			t.Errorf("%.20q is asked under another hash", u.s)
		}
	}
}

// missing asks for each unread text or piece once, the newest first, and
// for none that this request (got) or the cache knows already.
func TestMissingAsksWhatIsUnreadOnce(t *testing.T) {
	b := quietReader(t)
	long := strings.Join(longChat(100), "\n")
	cs := cut(long, b.size())
	if len(cs) < 5 {
		t.Fatalf("%d pieces: the long text is not long", len(cs))
	}
	piece := func(j int) string { return long[cs[j].at:cs[j].end] }
	got := map[[32]byte][]redact.Found{textSum(piece(1)): nil, textSum("answered"): nil}
	b.cache.mu.Lock()
	b.cache.put(textSum(piece(3)), nil)
	b.cache.put(textSum("cached"), nil)
	b.cache.mu.Unlock()

	texts := []string{"old", "twice", "answered", long, "cached", "twice", "new"}
	_, miss := b.known(texts, got)
	var want []string
	want = append(want, "new", "twice")
	for j := len(cs) - 1; j >= 0; j-- {
		if j != 1 && j != 3 {
			want = append(want, piece(j))
		}
	}
	want = append(want, "old")
	var asked []string
	for _, u := range b.missing(texts, miss, got, map[[32]byte]bool{}, nil) {
		asked = append(asked, u.s)
	}
	if !slices.Equal(asked, want) {
		t.Fatalf("asked %d texts %.12q\nwant %d %.12q", len(asked), asked, len(want), want)
	}
}

// What this request's own reads found answers for a text and for a piece
// of one, though the cache has let it go; a long text answered from its
// pieces is kept whole, so the next request doesn't put it together again.
func TestKnownFromTheRequestsOwnReads(t *testing.T) {
	b := quietReader(t)
	long := strings.Join(longChat(100), "\n")
	name := redact.Found{Start: 2, End: 9, Label: "person", Score: 1}
	got := map[[32]byte][]redact.Found{textSum("by Ada Lovelace"): {name}}
	cs := cut(long, b.size())
	for _, c := range cs {
		got[textSum(long[c.at:c.end])] = nil
	}
	at := cs[2]
	got[textSum(long[at.at:at.end])] = []redact.Found{name}
	out, miss := b.known([]string{"by Ada Lovelace", long}, got)
	if len(miss) != 0 {
		t.Fatalf("%d texts unread, with every read in hand", len(miss))
	}
	if len(out[0]) != 1 || out[0][0].Label != "person" {
		t.Errorf("the short text's finding is %v", out[0])
	}
	if len(out[1]) != 1 || out[1][0].Start < at.at || out[1][0].End > at.end {
		t.Errorf("the long text's finding is %v, want one in %v", out[1], at)
	}
	b.cache.mu.Lock()
	defer b.cache.mu.Unlock()
	if fs, ok := b.cache.get(textSum(long)); !ok || !slices.Equal(fs, out[1]) {
		t.Errorf("the long text is kept as %v, %v", fs, ok)
	}
}

// A chunk holds as many texts as fit in it with the separators between
// them, and is made once, at its length.
func TestJoinedChunksFit(t *testing.T) {
	half := strings.Repeat("x", 50)
	for _, c := range []struct{ size, chunks int }{{100 + len(sep), 1}, {100 + len(sep) - 1, 2}} {
		if chunks, _ := joinAt([]string{half, half}, c.size); len(chunks) != c.chunks {
			t.Errorf("two texts of 50 bytes make %d chunks of %d, want %d", len(chunks), c.size, c.chunks)
		}
	}
	texts, n := longChat(2000), 0
	for _, s := range texts {
		n += len(s)
	}
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	joinAt(texts, 64<<10)
	runtime.ReadMemStats(&m1)
	if got := float64(m1.TotalAlloc-m0.TotalAlloc) / float64(n); got > 1.5 {
		t.Errorf("joining the texts allocated %.2f times their length", got)
	}
}

// A request that stops waiting has every text read by then, one another
// request read while it waited too, and what it has doesn't change after
// it: its lists are its own, not the ones its reading goroutine crosses
// texts off and writes in.
func TestStoppedWaitHasWhatOthersRead(t *testing.T) {
	b := quietReader(t)
	texts := make([]string, 3) // a chunk each, the last read first
	for i := range texts {
		texts[i] = fmt.Sprintf("text %d: ", i) + strings.Repeat("some words of it. ", 300)
	}
	name := []redact.Found{{Start: 2, End: 9, Label: "person", Score: 1}}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	back := make(chan struct{})
	reads := 0
	b.classify = func(chunks []string) ([][]redact.Found, error) {
		switch reads++; reads {
		case 1: // meanwhile another request's read of the first ends
			b.cache.mu.Lock()
			b.cache.put(textSum(texts[0]), name)
			b.cache.mu.Unlock()
		case 2:
			stop()
			<-back
			return [][]redact.Found{name}, nil
		}
		return make([][]redact.Found, len(chunks)), nil
	}
	out, err := b.find(ctx, texts)
	close(back)
	b.readers.Wait()
	var p *Partial
	if !errors.As(err, &p) || p.Missing != 1 || p.Of != 3 {
		t.Fatalf("err = %v, want 2 of 3 texts read", err)
	}
	if !slices.Equal(out[0], name) {
		t.Errorf("the text another request read has %v, want %v", out[0], name)
	}
	if out[1] != nil {
		t.Errorf("the text read after the answer has %v in the answer", out[1])
	}
}

// What is read between the request's last look and its end is in what it
// goes with.
func TestPartialLooksOnceMore(t *testing.T) {
	b := quietReader(t)
	texts := []string{"by Ada Lovelace", "unread"}
	out, miss := b.known(texts, nil)
	name := []redact.Found{{Start: 3, End: 15, Label: "person", Score: 1}}
	b.cache.mu.Lock()
	b.cache.put(textSum(texts[0]), name)
	b.cache.mu.Unlock()
	ctx, stop := context.WithCancel(context.Background())
	stop()
	out, err := b.partial(ctx, texts, miss, out)
	var p *Partial
	if !errors.As(err, &p) || p.Missing != 1 || !slices.Equal(out[0], name) {
		t.Fatalf("out %v, err %v", out, err)
	}
}

func BenchmarkReadHistory(b *testing.B) {
	r := quietReader(b)
	texts := longChat(2000)
	b.ReportAllocs()
	for b.Loop() {
		r.cache.mu.Lock()
		r.cache.reset()
		r.cache.mu.Unlock()
		if _, err := r.find(context.Background(), texts); err != nil {
			b.Fatal(err)
		}
	}
}
