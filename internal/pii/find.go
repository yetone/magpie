package pii

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"math"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/yetone/magpie/internal/redact"
)

// Find is redact's Model: what the model finds in each of texts. A
// request's history comes back turn after turn, so what was found in a
// text is kept (by its hash, on disk too: cache.go) and the model is
// asked only about texts it hasn't seen. Those go to it joined into
// chunks of up to chunkSize: one pass over a few joined texts takes about
// what one over a single short text does (100 short messages: 683 ms one
// by one, 44 ms joined, on an M4 Pro's GPU). A text longer than
// pieceSize goes in overlapping pieces (pieces), each kept on its own, so
// a long text is read a piece at a time and what was read is kept even
// when the rest isn't (#3682).
func Find(texts []string) ([][]redact.Found, error) {
	return FindContext(context.Background(), texts)
}

// FindContext is Find for a caller that may stop waiting: when ctx ends
// (the client went away, or the caller's own bound) it returns at once,
// whether its turn hadn't come or pf-serve is on it, with what was known
// of the texts by then and a *Partial. The chunk pf-serve is on is finished all the same
// and its answers kept, so the request sent again finds them; the chunks
// after it are left. Between chunks the turn is given up and taken again,
// so a short request waiting for it goes before the rest of a long one.
func FindContext(ctx context.Context, texts []string) ([][]redact.Found, error) {
	return pf.find(ctx, texts)
}

// backend is one model's side of FindContext: its turn and the requests
// waiting for it, what it found (cache, on disk at path), and how it is
// asked (classify, with turn held) unless it failed a while ago
// (heldBack).
type backend struct {
	turn     chan struct{}
	waiting  *atomic.Int32
	cache    *lru
	disk     *diskState
	path     func() string
	classify func([]string) ([][]redact.Found, error)
	heldBack func() error
	// chunk is how long a chunk of joined texts grows, and a long text's
	// piece is at most: chunkSize where 0. A request that stops waiting
	// leaves the model finishing the chunk it is on, so a model that reads
	// on the CPU has short ones.
	chunk int
	// sent are the texts and pieces a request went without the model's
	// reading (by hash): what a request sent unread before.
	sent sentSet
	// queue are the requests waiting for turn, the least left to read
	// first
	queue queue
	// reading are the texts and pieces requests read now: where turn
	// lets more than one read at once, a request with one of them waits
	// for that read instead of reading it beside it (subagents started
	// at once send one system prompt each)
	reading map[[32]byte]chan struct{} // guarded by cache.mu
	// later are the texts read after their requests were answered, by the
	// start of their hash: one copy of each, for all such readings
	// (keepLater)
	later map[uint64]*unread // guarded by cache.mu
	// speed is how fast the model read of late, in bytes a second
	// (math.Float64bits; 0 before it has read a chunk): what wontFit
	// judges a request's time by
	speed atomic.Uint64
	// readers are find's reads going on, after their answers too
	readers sync.WaitGroup
}

func (b *backend) size() int {
	if b.chunk > 0 {
		return b.chunk
	}
	return chunkSize
}

// Bounded is ctx for a request that doesn't wait for every text it has
// to be read: masking's default, which waits a short while and lets the
// rules mask alone after it (internal/masking). Of what a request before
// it already went without the model's reading (an agent's history,
// resumed or never read, sent again on every turn), it reads backlogCap
// at most, after its answer, and answers with nothing found for the
// rest. (It read that share before its answer until 12-19, a chunk of
// every request's wait for text that goes as it went: redact's
// sentSpans.) Before, each request read such a history oldest first on every
// core, and a long one kept the CPU busy for as long as requests came
// while what was new in them waited behind it (xinvxueyuan and shensmart
// on Discord, 10-28: 13 cores of a 32-core Linux box).
func Bounded(ctx context.Context) context.Context { return context.WithValue(ctx, boundedKey{}, true) }

type boundedKey struct{}

// IsBounded says whether ctx is Bounded.
func IsBounded(ctx context.Context) bool { v, _ := ctx.Value(boundedKey{}).(bool); return v }

// TellUnread is ctx for a caller that has to know whether every text was
// read: v is set where a Find for it answers without that, an answer with
// no error included (Bounded's, of texts an earlier request sent unread).
func TellUnread(ctx context.Context, v *atomic.Bool) context.Context {
	return context.WithValue(ctx, unreadKey{}, v)
}

type unreadKey struct{}

// SayUnread says a text of ctx's Find was not read (TellUnread).
func SayUnread(ctx context.Context) {
	if v, _ := ctx.Value(unreadKey{}).(*atomic.Bool); v != nil {
		v.Store(true)
	}
}

// Full is ctx for a caller that needs every text read, not the early
// answer for what an earlier request sent unread: a rule pack is asked
// for all of its texts and fails closed if any is left.
func Full(ctx context.Context) context.Context { return context.WithValue(ctx, fullKey{}, true) }

type fullKey struct{}

func isFull(ctx context.Context) bool { v, _ := ctx.Value(fullKey{}).(bool); return v }

// backlogCap is how much of what was sent unread before a Bounded request
// reads: one chunk of AstrLink Guard's, so a backlog is still read, a
// little a request.
const backlogCap = guardChunk

// sentSet is a set of hashes, the newest sentMax or more of those added.
// It is kept on disk beside the cache file (saveSent), so a restart
// doesn't take a history sent unread before it for text a request adds.
type sentSet struct {
	mu        sync.Mutex
	cur, prev map[[32]byte]bool
	// fresh are the hashes added since the set was last written, sentKept
	// at most: past that, and after a write that failed, lost says the
	// whole set is to be written
	fresh [][32]byte
	lost  bool
}

const sentMax = 50000

// mark adds us, and says which were in the set already.
func (s *sentSet) mark(us []unit) map[[32]byte]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := make(map[[32]byte]bool, len(us)) // most of a history was sent before
	for _, u := range us {
		if s.cur[u.k] || s.prev[u.k] {
			was[u.k] = true
		}
	}
	for _, u := range us {
		if !was[u.k] && !s.cur[u.k] && !s.lost {
			if len(s.fresh) < sentKept {
				s.fresh = append(s.fresh, u.k)
			} else {
				s.fresh, s.lost = nil, true
			}
		}
		s.add(u.k)
	}
	return was
}

// add puts k in the newest generation; s.mu is held.
func (s *sentSet) add(k [32]byte) {
	if s.cur == nil || len(s.cur) >= sentMax {
		s.prev, s.cur = s.cur, map[[32]byte]bool{}
	}
	s.cur[k] = true
}

// keep adds ks, read from the file, as sent before.
func (s *sentSet) keep(ks [][32]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range ks {
		s.add(k)
	}
}

// takeFresh is the hashes added since the set was last written but those
// drop says to leave out, or whole when the whole set is to be written.
// The caller holds what drop reads.
func (s *sentSet) takeFresh(drop func([32]byte) bool) (ks [][32]byte, whole bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ks, s.fresh = slices.DeleteFunc(s.fresh, drop), nil
	return ks, s.lost
}

// take is the set's hashes but those drop says to leave out, the newest
// generation first and max at most, for a write of the whole set. The
// caller holds what drop reads.
func (s *sentSet) take(drop func([32]byte) bool, max int) (ks [][32]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fresh, s.lost = nil, false
	for k := range s.cur {
		if len(ks) >= max {
			return ks
		}
		if !drop(k) {
			ks = append(ks, k)
		}
	}
	for k := range s.prev {
		if len(ks) >= max {
			return ks
		}
		if !s.cur[k] && !drop(k) {
			ks = append(ks, k)
		}
	}
	return ks
}

// again says the set wasn't written after all: the next take writes it.
func (s *sentSet) again() {
	s.mu.Lock()
	s.fresh, s.lost = nil, true
	s.mu.Unlock()
}

// pf is Privacy Filter's, run by pf-serve.
var pf = &backend{turn: turn, waiting: &waiting, cache: cache, disk: &disk, path: cachePath,
	classify: classify, heldBack: heldBack}

func (b *backend) find(ctx context.Context, texts []string) ([][]redact.Found, error) {
	return b.findWith(ctx, texts, b.classify)
}

func (b *backend) findWith(ctx context.Context, texts []string, classify func([]string) ([][]redact.Found, error)) ([][]redact.Found, error) {
	b.loadCache()
	out, miss := b.known(texts, nil)
	if len(miss) == 0 {
		return out, nil
	}
	// what a request goes without the model's reading, or with it, is
	// sent now: what was sent unread before is the backlog
	lenient := IsBounded(ctx)
	full := isFull(ctx)
	seen := make(map[[32]byte]bool, len(miss))
	left := b.missing(miss, nil, seen, nil)
	backlog := b.sent.mark(left)
	if len(backlog) < len(left) {
		b.saveSentSoon() // what is new in the set is kept for after a restart
	}
	// A request with a bound (masking's waits) or a Bounded one is
	// answered once all that is left is the backlog, or text of its own
	// the model hasn't time for before the bound (skip), and the rest is
	// read after it, to that bound (afterSent), behind every request
	// whose answer waits for the model. One without (a rule pack's, a
	// caller of Find's own) waits for every text.
	until, bounded := ctx.Deadline()
	early := !full && (bounded || lenient)
	if ctx.Err() != nil {
		return b.partial(ctx, miss, out)
	}
	if err := b.heldBack(); err != nil {
		return nil, err
	}
	type result struct {
		out [][]redact.Found
		err error
	}
	done := make(chan result, 1)
	// queued is whether the goroutine below waits for a turn: a request
	// whose ctx ends then leaves the queue before find returns, as when
	// it took its first turn on the caller's goroutine
	var queued atomic.Bool
	b.readers.Add(1)
	// the goroutine below has lists of its own: this one may answer with
	// what is known (partial) while it reads. Their pieces, hashed by
	// missing above, are only read from here on. ctx is its own variable
	// too: it lets go of the request once that is answered.
	go func(ctx context.Context, out [][]redact.Found, miss []*unread) {
		defer b.readers.Done()
		held, heldAfter := false, false // the turn, and whether taken after the answer
		defer func() {
			if held {
				b.give(heldAfter)
			}
		}()
		// the request is answered once; after an early answer the reading
		// goes on under rctx, the request's bound without the request
		answered := false
		answer := func(r result) {
			if !answered {
				answered = true
				done <- r
			}
		}
		rctx := ctx
		// what this call's chunks found, by hash, whatever the cache
		// lets go of meanwhile
		got := map[[32]byte][]redact.Found{}
		miss = b.still(miss, got, out)
		read := 0                   // of the backlog
		skip := map[[32]byte]bool{} // own text there is no time for
		// own is what of a Bounded request's text wasn't sent before it,
		// once it is answered: a few texts, when most of a history is
		// the backlog, and many readings wait here with theirs
		var own map[[32]byte]bool
		old := func(k [32]byte) bool {
			if answered {
				return lenient && !own[k]
			}
			return backlog[k]
		}
		// pick is what the model reads next of what is left: before the
		// answer, what the request adds that there is time for; after
		// it, the rest (of a Bounded request's backlog, backlogCap)
		pick := func() []unit {
			if seen == nil {
				seen = map[[32]byte]bool{}
			}
			left = b.missing(miss, got, seen, left[:0])
			keep := left[:0]
			for _, u := range left {
				switch {
				case !early:
				case !answered:
					if old(u.k) || skip[u.k] {
						continue
					}
				case lenient:
					if old(u.k) && read >= backlogCap {
						continue
					}
				}
				keep = append(keep, u)
			}
			return keep
		}
		for len(miss) > 0 {
			// a caller that stopped waiting leaves the chunks after this
			// one: the turn isn't taken again for them (a select on a
			// free turn and an ended ctx picks either)
			if rctx.Err() != nil {
				answer(result{nil, errWaitEnded})
				return
			}
			units := pick()
			// latest is when the turn must come by for the model to read
			// what the request waits for before its bound (zero: no such
			// time, it waits for its turn as long as rctx lives)
			var latest time.Time
			if early && !answered {
				if bounded {
					latest = b.wontFit(units, until, skip, held)
					units = pick()
				}
				if len(units) == 0 {
					// before the turn: nothing it waits for is left
					var err error = afterSent
					if len(skip) > 0 {
						err = errWontFit
					} else if lenient {
						err = nil // as before: nothing found in the rest
						SayUnread(ctx)
					}
					if err != nil {
						err = &Partial{Missing: len(miss), Of: len(out), Err: err}
					}
					answer(result{slices.Clone(out), err})
					// many requests wait here at once, up to until, for
					// one model: none keeps its body, its ctx's values or
					// the texts the model has read (keepLater)
					rctx = context.Background()
					if bounded {
						var stop context.CancelFunc
						rctx, stop = context.WithDeadline(rctx, until)
						defer stop()
					}
					ctx = rctx
					b.keepLater(miss)
					defer func() { b.letGo(miss) }()
					// nor lists of what it asked: out was for the answer,
					// and what is left is told by miss alone, with own for
					// what counts towards backlogCap
					if lenient {
						own = map[[32]byte]bool{}
						for _, u := range b.missing(miss, got, seen, left[:0]) {
							if !backlog[u.k] {
								own[u.k] = true
							}
						}
					}
					out, backlog, skip, latest = nil, nil, nil, time.Time{}
					units = pick()
				}
			}
			if len(units) == 0 {
				if answered {
					break // a Bounded request's backlog past its cap
				}
				miss = b.still(miss, got, out)
				continue
			}
			// the turn is given back between chunks: a request waiting
			// with less to read, or one whose answer waits while this one
			// reads after its own, goes before the next chunk
			n := 0
			for _, u := range units {
				n += len(u.s)
			}
			var give func()
			if held {
				was := heldAfter
				give = func() { b.give(was) }
				held = false
			}
			tctx, stop := rctx, context.CancelFunc(func() {})
			if !latest.IsZero() {
				tctx, stop = context.WithDeadline(rctx, latest)
			}
			if answered {
				// many readings wait here at once: what to read is
				// listed again once it is this one's turn
				units, left, seen = nil, nil, nil
			}
			queued.Store(true)
			took := b.takeTurn(tctx, n, answered, give)
			queued.Store(false)
			stop()
			if !took && rctx.Err() == nil && !latest.IsZero() {
				// the turn came too late for what the request waits
				// for: it goes now, and that is read after it
				for _, u := range units {
					skip[u.k] = true
				}
				continue
			}
			if !took {
				answer(result{nil, errWaitEnded})
				return
			}
			held, heldAfter = true, answered
			// the one ahead may have failed: those queued behind it
			// don't each try again, minutes apiece
			if err := b.heldBack(); err != nil {
				answer(result{nil, err})
				return
			}
			// read again: the requests before this one in turn had most
			// of a history in common with it, and asked already
			if miss = b.still(miss, got, out); len(miss) == 0 {
				break
			}
			if units = pick(); len(units) == 0 {
				continue
			}
			chunks, parts, wait, release := b.claim(units)
			if len(chunks) == 0 {
				// Another request is reading the remaining texts or has
				// already finished them since we looked in the cache.
				if wait != nil {
					select {
					case <-wait:
					case <-rctx.Done():
						answer(result{nil, errWaitEnded})
						return
					}
				}
				miss = b.still(miss, got, out)
				continue
			}
			began := time.Now()
			found, err := classifySafely(classify, chunks[:1])
			if err != nil {
				release()
				answer(result{nil, err})
				return
			}
			b.learn(len(chunks[0]), time.Since(began))
			b.cache.mu.Lock()
			for _, p := range parts[0] {
				k := textSum(p.s)
				if old(k) {
					read += len(p.s)
				}
				got[k] = spread(p.s, within(found[0], p.at, p.at+len(p.s)))
				b.cache.put(k, got[k])
			}
			b.cache.mu.Unlock()
			release()
			b.saveSoon()
			miss = b.still(miss, got, out)
		}
		answer(result{out, nil})
	}(ctx, slices.Clone(out), slices.Clone(miss))
	select {
	case r := <-done:
		if r.err == errWaitEnded {
			return b.partial(ctx, miss, out)
		}
		return r.out, r.err
	case <-ctx.Done():
		if queued.Load() {
			// it leaves the queue at once: takeTurn watches ctx
			if r := <-done; r.err != errWaitEnded {
				return r.out, r.err
			}
		}
		return b.partial(ctx, miss, out)
	}
}

// classifySafely is classify(texts), with a panic in it this request's
// error: it runs on a goroutine of the request's find, where a panic
// would end magpie and every request it serves (#4553, a stray byte in
// an embeddings input on Windows). The request is held back, as for a
// model that failed, and the model isn't counted as failed for the
// requests after it.
func classifySafely(classify func([]string) ([][]redact.Found, error), texts []string) (out [][]redact.Found, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("pii: the local model panicked reading a request: %v\n%s", r, debug.Stack())
			out, err = nil, fmt.Errorf("the local masking model failed reading this request (%v)", r)
		}
	}()
	return classify(texts)
}

// keepLater keeps miss for a reading that goes on after its request was
// answered. Each text is one copy however many readings wait for it, and
// each of them has a pointer to it alone. An agent sends its whole history
// on every turn, and each turn's reading waits for the same texts of it:
// with 16 conversations going, each kept a copy of all of its own, and
// then a list of where each text was, its hash and its pieces. still lets
// go of a text once it is read, and letGo of what a reading leaves.
func (b *backend) keepLater(miss []*unread) {
	b.cache.mu.Lock()
	defer b.cache.mu.Unlock()
	if b.later == nil {
		b.later = make(map[uint64]*unread, len(miss))
	}
	for i, u := range miss {
		at := u.at()
		l := b.later[at]
		if l == nil {
			l = u
			b.later[at] = l
		} else if l.k != u.k {
			l = u // another text whose hash starts alike: a copy of its own
		}
		l.waiting++
		miss[i] = l
	}
}

// letGo ends keepLater for miss.
func (b *backend) letGo(miss []*unread) {
	b.cache.mu.Lock()
	defer b.cache.mu.Unlock()
	for _, u := range miss {
		b.letGoOf(u)
	}
}

// letGoOf is letGo for one text; b.cache.mu is held.
func (b *backend) letGoOf(u *unread) {
	if u.waiting--; u.waiting > 0 {
		return
	}
	if at := u.at(); b.later[at] == u {
		delete(b.later, at)
	}
	if len(b.later) == 0 {
		b.later = nil // a map keeps the room of the most it ever held
	}
}

// still is which of miss are still missing, with got (this call's
// answers) and what others' requests found meanwhile; out gets what is
// known of the rest. A reading after the answer (keepLater) has no out,
// and lets go of the rest. What is left is kept in miss's own memory.
func (b *backend) still(miss []*unread, got map[[32]byte][]redact.Found, out [][]redact.Found) []*unread {
	left := miss[:0]
	b.cache.mu.Lock()
	defer b.cache.mu.Unlock()
	for _, u := range miss {
		fs, ok := b.have(u.s, u.k, got)
		if !ok {
			fs, ok = b.joined(u, got)
		}
		switch {
		case !ok:
			left = append(left, u)
		case out != nil:
			out[u.i] = fs
		default:
			b.letGoOf(u)
		}
	}
	clear(miss[len(left):]) // the texts read aren't held by the list
	return left
}

// claim takes the first chunk still to read. A request can finish and
// release a text between missing and claim, so check the cache and the
// reads in progress under the same lock. A waiter looks again when
// the first read it found ends.
func (b *backend) claim(units []unit) (chunks []string, parts [][]part, wait <-chan struct{}, release func()) {
	var rest []string
	var ks [][32]byte
	var n int
	b.cache.mu.Lock()
	for _, u := range units {
		if c := b.reading[u.k]; c != nil {
			if wait == nil {
				wait = c
			}
			continue
		}
		if b.cache.knows(u.k, len(u.s)) {
			continue
		}
		if len(rest) > 0 && n+len(u.s) > b.size() {
			break
		}
		rest = append(rest, u.s)
		ks = append(ks, u.k)
		n += len(u.s) + len(sep)
	}
	if len(rest) == 0 {
		b.cache.mu.Unlock()
		return nil, nil, wait, func() {}
	}
	if b.reading == nil {
		b.reading = make(map[[32]byte]chan struct{})
	}
	c := make(chan struct{})
	for _, k := range ks {
		b.reading[k] = c
	}
	b.cache.mu.Unlock()
	chunks, parts = joinAt(rest, b.size())
	return chunks, parts, wait, func() {
		b.cache.mu.Lock()
		for _, k := range ks {
			delete(b.reading, k)
		}
		b.cache.mu.Unlock()
		close(c)
	}
}

// learn takes in that the model read a chunk of n bytes in d: speed
// follows the chunks of late, a slower one at once and a faster one a
// little at a time, so what wontFit judges by is the speed a request
// gets while others read beside it too. A short chunk says more about
// the model's start than its speed, and is left out.
func (b *backend) learn(n int, d time.Duration) {
	if n < learnMin || d <= 0 {
		return
	}
	v := float64(n) / d.Seconds()
	if old := math.Float64frombits(b.speed.Load()); old > 0 {
		w := 0.2
		if v < old {
			w = 0.5
		}
		v = old*(1-w) + v*w
	}
	b.speed.Store(math.Float64bits(v))
}

// learnMin is the shortest chunk learn takes in.
const learnMin = 1 << 10

// fitShare is how much of a request's time left the model's reading of
// what the request adds may take, at its speed of late: the rest is room
// for chunks read slower than that, beside another request's. A CPU
// model's chunks read at once took 0.7 to 1.4 times what its speed of
// late said (TestWaitsBench).
const fitShare = 0.7

// wontFit says whether the model reads own, what a request adds (not the
// backlog, not got), before until, at its speed of late (speed), in
// fitShare of the time to it, with the request holding a turn (held) or
// not. It does: wontFit gives the latest time the
// request's next turn may come for that. It doesn't: all of it goes in
// skip, and wontFit gives no time. Before anything is known of speed,
// it does, with no latest time. A request with all it adds in skip is
// answered at once (find), with the rules' and the word lists' masking
// of that text, and the model reads it after.
//
// Until 12-19 the newest texts that fit were waited for and the rest
// skipped, at 1.5 times that speed: the plan for a request the model
// couldn't finish was as long as its bound, or longer, and it waited
// out its whole bound every time. MoChou on Discord (AstrLink Guard on
// a 4-core Xeon, two of its cores the model's, requests of 92 to 742
// texts) had a median of 2019 ms with masking's 2s wait, and a P90 of
// 14.4s with the 15s one; TestWaitsBench, at about their speed, 1.95s,
// with 23 of 50 requests cut by the bound in a chunk's read.
func (b *backend) wontFit(own []unit, until time.Time, skip map[[32]byte]bool, held bool) time.Time {
	v := math.Float64frombits(b.speed.Load())
	if v <= 0 || len(own) == 0 {
		return time.Time{}
	}
	n := 0
	for _, u := range own {
		n += len(u.s)
	}
	read := time.Duration(float64(n) / v * float64(time.Second))
	need := read
	// every turn taken by others: one waits for a chunk at least
	others := len(b.turn)
	if held {
		others--
	}
	if others >= cap(b.turn) {
		need += time.Duration(float64(min(n, b.size())) / v * float64(time.Second))
	}
	if float64(need) <= float64(time.Until(until))*fitShare {
		return until.Add(-time.Duration(float64(read) / fitShare))
	}
	for _, u := range own {
		skip[u.k] = true
	}
	return time.Time{}
}

// errWontFit is a Partial's Err for a request answered before its bound
// because what it added that is left would take the model past it
// (wontFit): the same as its bound running out, sooner. That text goes
// with the rules' masking alone, as at the bound, and the model reads it
// after the request.
var errWontFit = fmt.Errorf("the model wouldn't read the rest before the wait ran out: %w", context.DeadlineExceeded)

// errWaitEnded is find's own word that its caller stopped waiting.
var errWaitEnded = errors.New("the wait ended")

// afterSent is a Partial's Err for a request that waits for every text
// (masking's strict wait) answered once all that is left is what an
// earlier request already sent without the model's reading. Such a text
// goes as it went on the same route (redact's sentSpans): what the model
// finds in it now changes nothing in it, and only makes known a value to
// mask in text after it (learnLate). So the request goes, and the model
// reads on to the request's bound, keeping what it finds for the next
// one. Before, a resumed or never-read history was read on every request
// until the strict wait's 15s ran out, newest first: on a 4-core Linux
// CPU a 60-turn Claude Code session resumed waited 15s, 15s, 15s and 7.8s
// on its first four requests, each for text the vendor already had
// (gaubeebangeel on X, 11-13: first tokens at 30-40s with masking on,
// 10-15s off). On another route (the user picked another provider) such
// a text has the model's finds of now, and goes with the rules' alone
// until the model has read it.
var afterSent = errors.New("what is left was sent before without the model's reading, and is read after the request")

// Partial is Find's error when its caller stopped waiting (ctx ended)
// before the model had read every text. What Find returns with it is
// what was known of each text by then, read before or meanwhile, by
// this request or another's; a text the model hadn't read has nil, as
// one it found nothing in has. Before, such a wait gave nothing at all,
// not even for texts read turns ago, and a caller holding a request back
// for the model held it back whole (xRayySummers on X: a burst of
// requests with text the model hadn't read queued for up to 290s, and
// each that stopped waiting was "masking failed, so nothing was sent").
type Partial struct {
	// Missing of Of texts the model hadn't read
	Missing, Of int
	Err         error
}

func (p *Partial) Error() string {
	return fmt.Sprintf("the local masking model read %d of %d texts in time: %v", p.Of-p.Missing, p.Of, p.Err)
}

func (p *Partial) Unwrap() error { return p.Err }

// partial is what is known of the texts now that ctx ended, and a Partial
// that says how much isn't: out and miss are what known said of them.
func (b *backend) partial(ctx context.Context, miss []*unread, out [][]redact.Found) ([][]redact.Found, error) {
	miss = b.still(miss, nil, out)
	return out, &Partial{Missing: len(miss), Of: len(out), Err: waitErr(ctx)}
}

// takeTurn waits for the model's turn while ctx lives, counted as
// waiting, for a request with left bytes still to read; false when ctx
// ended first. Of the requests waiting, the one with the least left takes
// the turn next (the first to come of those with as little): a request of
// a few lines goes before the next chunk of a long one, and of every
// other long one waiting. Before, they took it in the order they came,
// and a short request waited a chunk of each long one ahead of it: on a
// 4-core CPU, a second or more apiece, past masking's default wait of 2s
// with two ahead (wangwu25685333 on X, 10-29: requests of 1.4K tokens
// waited 8.5s behind a fresh session's 31.5K, and their client gave up at
// 20s).
//
// A request already answered (after: reading for the requests after it)
// goes after every request whose answer waits for the model, and reads
// only while none holds the turn: on a CPU they share the model's
// cores (guard.Cores), and such a read took cores from the one waited
// for. Before,
// one answered with a little of an earlier request's backlog left went
// before a request with more of its own to read, and beside it (MoChou
// on Discord, 12-19: a 4-core CPU, first tokens 2 to 15s late).
//
// A request giving back the turn it holds (between its chunks) passes
// give, which takeTurn calls once the request is in the queue: one
// answered can't take the turn in between.
func (b *backend) takeTurn(ctx context.Context, left int, after bool, give func()) bool {
	b.waiting.Add(1)
	defer b.waiting.Add(-1)
	w := b.queue.add(left, after)
	defer b.queue.remove(w)
	if give != nil {
		give()
	}
	for {
		turn := b.turn
		if !b.queue.next(w) {
			turn = nil // which nothing is ever sent on
		}
		select {
		case turn <- struct{}{}:
			if !after {
				b.queue.hold(1)
			}
			return true
		case <-w.look:
		case <-ctx.Done():
			return false
		}
	}
}

// give gives back a turn takeTurn gave, taken after the request's
// answer or not.
func (b *backend) give(after bool) {
	if !after {
		b.queue.hold(-1)
	}
	<-b.turn
}

// queue are the requests waiting for a backend's turn. Its zero value is
// empty.
type queue struct {
	mu      sync.Mutex
	seq     uint64
	waiters map[*waiter]bool
	// held is how many requests not answered yet hold the turn
	held int
	// first is the one to take the turn next, nil when none may
	first *waiter
}

// waiter is a request in a queue: left bytes to read, seq-th to come,
// after its answer or not.
type waiter struct {
	left  int
	seq   uint64
	after bool
	// look is sent to when w has become the first, or no longer is
	look chan struct{}
}

// before says whether w takes the turn before o.
func (w *waiter) before(o *waiter) bool {
	if w.after != o.after {
		return o.after
	}
	if w.left != o.left {
		return w.left < o.left
	}
	return w.seq < o.seq
}

// add puts a request with left bytes to read in q.
func (q *queue) add(left int, after bool) *waiter {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.seq++
	w := &waiter{left: left, seq: q.seq, after: after, look: make(chan struct{}, 1)}
	if q.waiters == nil {
		q.waiters = map[*waiter]bool{}
	}
	q.waiters[w] = true
	q.settle()
	return w
}

// remove takes w out of q.
func (q *queue) remove(w *waiter) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.waiters, w)
	q.settle()
}

// hold counts n more requests not answered yet holding the turn.
func (q *queue) hold(n int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.held += n
	q.settle()
}

// settle finds who is first now, and tells it and the one that was; q.mu
// is held. The others wait on: each time a request came or went, or took
// or gave back the turn, all of them were woken to find it still wasn't
// theirs: ~150 wake-ups a request with some 30 waiting.
func (q *queue) settle() {
	var first *waiter
	for w := range q.waiters {
		if w.after && q.held > 0 {
			continue
		}
		if first == nil || w.before(first) {
			first = w
		}
	}
	if first == q.first {
		return
	}
	for _, w := range [2]*waiter{q.first, first} {
		if w != nil {
			select {
			case w.look <- struct{}{}:
			default: // told already, and it hasn't looked yet
			}
		}
	}
	q.first = first
}

// next says whether w is the one to take the turn next. When that changes
// w.look is sent to.
func (q *queue) next(w *waiter) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.first == w
}

// waitErr is a request's that stopped waiting for the model.
func waitErr(ctx context.Context) error {
	return fmt.Errorf("stopped waiting for the local masking model: %w", context.Cause(ctx))
}

// textSum is s's SHA-256, read where s is: sha256.Sum256([]byte(s)) copied
// every text it hashed first, 2.9 GB of a live magpie's 111 GB in 10
// hours, nearly all of it known's look at each text of every request.
// Sum256 only reads what it is given.
func textSum(s string) [32]byte {
	return sha256.Sum256(unsafe.Slice(unsafe.StringData(s), len(s)))
}

// unread is a text neither got nor the cache knows whole: it, its place in
// the request's texts, its hash, and the pieces the model reads it in
// when it is too long for one read. It is hashed and cut once a request:
// each look at what is left hashed and cut all of it again, five or more
// times before the model read a word, then three times a chunk.
// All but ps and waiting stay as they were made: a request and the
// readings after it have the same ones.
type unread struct {
	s string
	i int32
	// waiting is how many readings after their answers have it
	// (keepLater); guarded by cache.mu
	waiting int32
	k       [32]byte
	ps      []piece // hashed under cache.mu
}

// at is u's place in backend.later.
func (u *unread) at() uint64 { return binary.LittleEndian.Uint64(u.k[:]) }

// piece is a part of a long text, hashed (sum) when first asked for.
type piece struct {
	span
	k      [32]byte
	summed bool
}

// sum is the hash of p's part of t.
func (p *piece) sum(t string) [32]byte {
	if !p.summed {
		p.k, p.summed = textSum(t[p.at:p.end]), true
	}
	return p.k
}

// unit is a text or piece to ask the model about, and its hash.
type unit struct {
	s string
	k [32]byte
}

// known is what is known of texts, from got (this call's answers) and the
// cache, and which texts it isn't. A text kept whole is taken as it is;
// a long one is put together from its pieces, once all of them are known,
// and kept whole then too.
func (b *backend) known(texts []string, got map[[32]byte][]redact.Found) (out [][]redact.Found, miss []*unread) {
	out = make([][]redact.Found, len(texts))
	b.cache.mu.Lock()
	defer b.cache.mu.Unlock()
	for i, t := range texts {
		k := textSum(t)
		fs, ok := b.have(t, k, got)
		if ok {
			out[i] = fs
			continue
		}
		u := &unread{s: t, i: int32(i), k: k}
		if len(t) > b.size() {
			cs := cut(t, b.size())
			u.ps = make([]piece, len(cs))
			for j, c := range cs {
				u.ps[j].span = c
			}
			fs, ok = b.joined(u, got)
		}
		if !ok {
			miss = append(miss, u)
			continue
		}
		out[i] = fs
	}
	return out, miss
}

// have is what got or the cache knows of s, whose hash is k; b.cache.mu
// is held.
func (b *backend) have(s string, k [32]byte, got map[[32]byte][]redact.Found) ([]redact.Found, bool) {
	if fs, ok := got[k]; ok {
		return fs, true
	}
	return b.cache.inside(k, len(s))
}

// knows says got or the cache has s, whose hash is k; b.cache.mu is held.
func (b *backend) knows(s string, k [32]byte, got map[[32]byte][]redact.Found) bool {
	if _, ok := got[k]; ok {
		return true
	}
	return b.cache.knows(k, len(s))
}

// joined is what is known of u from its pieces, once all of them are
// known: it is kept whole then. b.cache.mu is held.
func (b *backend) joined(u *unread, got map[[32]byte][]redact.Found) ([]redact.Found, bool) {
	if u.ps == nil {
		return nil, false
	}
	t := u.s
	var all []redact.Found
	for j := range u.ps {
		p := &u.ps[j]
		fs, ok := b.have(t[p.at:p.end], p.sum(t), got)
		if !ok {
			return nil, false
		}
		for _, f := range fs {
			all = append(all, redact.Found{Start: f.Start + p.at, End: f.End + p.at, Label: f.Label, Score: f.Score})
		}
	}
	fs := spread(t, merge(all))
	b.cache.put(u.k, fs)
	return fs, true
}

// chunkSize is how long a chunk of joined texts grows, by default
// (Privacy Filter's: backend.chunk).
const chunkSize = 12 << 10

// guardChunk is AstrLink Guard's: about 1,200 tokens, three of its
// windows, a second on 4 cores where 12 KB took several.
const guardChunk = 4 << 10

// pieceSize is how long a piece of a long text is at most, and
// pieceOverlap how much of the piece before it each piece after the first
// reads again, so a name or a secret cut by one piece's end is whole in
// the next. 12 KB is 1.6s of an RX 470/580's time, 0.4s of an M4 Pro's,
// well inside classifyTimeout; a 480 KB text whole was 90s on the RX
// 470/580, past the gateway's 2 minutes on its CPU, and kept nothing when
// cut off (#3682).
const (
	pieceSize    = chunkSize
	pieceOverlap = 1 << 10
)

// span is a piece of a text: t[at:end].
type span struct{ at, end int }

// pieces cuts t into pieces of at most pieceSize, each after the first
// beginning pieceOverlap before the one before ends. A piece ends after a
// line's end in its second half, else after a space there (which one is
// the text's own choice: landmark), else at a rune's start; the next
// begins after a line's end in the first half of the overlap, else after
// a space there, else at a rune's start. A text of pieceSize or less is
// one piece; an empty one none.
func pieces(t string) []span { return cut(t, pieceSize) }

// cut is pieces, of at most size each.
func cut(t string, size int) []span {
	if t == "" {
		return nil
	}
	if len(t) <= size {
		return []span{{0, len(t)}}
	}
	var out []span
	for at := 0; ; {
		end := at + size
		if end >= len(t) {
			return append(out, span{at, len(t)})
		}
		half := at + size/2
		if i := landmark(t, half, end, '\n'); i >= 0 {
			end = i
		} else if i := landmark(t, half, end, ' '); i >= 0 {
			end = i
		} else {
			for end > half && !utf8.RuneStart(t[end]) {
				end--
			}
		}
		out = append(out, span{at, end})
		next := end - pieceOverlap
		if i := strings.IndexByte(t[next:end-pieceOverlap/2], '\n'); i >= 0 {
			next += i + 1
		} else if i := strings.IndexByte(t[next:end-pieceOverlap/2], ' '); i >= 0 {
			next += i + 1
		} else {
			// to end at most: text that isn't UTF-8 can have no rune's
			// start up to it, or to the text's end (a run of stray
			// continuation bytes read past it and panicked, #4553)
			for next < end && !utf8.RuneStart(t[next]) {
				next++
			}
		}
		at = next
	}
}

// landmark is where in t[from:to] a piece ends after c: of the places
// after a c there, the one whose landmarkLen bytes before it hash least;
// -1 where there is no c. The choice is the text's own, not its distance
// from the piece's start, so a text edited before it (a line added to an
// agent's memory, a name in its workspace changed) is cut at the same
// places after the edit once one end meets an end of before, and those
// pieces are known by hash. Before, a piece ended after the last c
// there, and an edit that moved what followed by a few bytes moved every
// piece after it: of a 40 KB system prompt's 13 pieces, a fresh session
// of the same agent had 5 read again on average and all 13 at worst for
// a line of it edited (wangwu25685333 on X, 10-29: 98.8s of a
// 31.5K-token Hermes request on a 4-core CPU). Now 1.6 and 3 of 18.
func landmark(t string, from, to int, c byte) int {
	best, at := uint64(0), -1
	for i := from; i < to; i++ {
		if t[i] != c {
			continue
		}
		e := i + 1
		h := uint64(14695981039346656037) // FNV-1a
		for _, b := range []byte(t[max(0, e-landmarkLen):e]) {
			h ^= uint64(b)
			h *= 1099511628211
		}
		if at < 0 || h < best {
			best, at = h, e
		}
	}
	return at
}

// landmarkLen is how much of the text before a place landmark hashes:
// enough that two lines alike but for a word or a number differ.
const landmarkLen = 48

// spread is fs with each value they found (minSpread bytes or more) found
// wherever else it is in t, as sure as the surest of its finds there, and
// of its label. The model is less sure of a value the more often it has
// read it in a text: an address on 400 lines alike was found on every
// line, at 0.90 on some and 0.50 on most, and masking (0.8) left 346 of
// them as they were (wangwu25685333 on X, 10-29: "a few of 400",
// thought to be where the text was cut; the 400 were left alike with the
// pieces cut elsewhere). A value found but not sure anywhere stays as
// unsure as it was.
func spread(t string, fs []redact.Found) []redact.Found {
	type find struct {
		label string
		score float64
	}
	best := map[string]find{}
	for _, f := range fs {
		v := t[f.Start:f.End]
		if len(v) < minSpread {
			continue
		}
		if b, ok := best[v]; !ok || f.Score > b.score {
			best[v] = find{f.Label, f.Score}
		}
	}
	if len(best) == 0 {
		return fs
	}
	out := slices.Clone(fs)
	more := false
	for v, b := range best {
		for at := 0; ; {
			i := strings.Index(t[at:], v)
			if i < 0 {
				break
			}
			out = append(out, redact.Found{Start: at + i, End: at + i + len(v), Label: b.label, Score: b.score})
			more = true
			at += i + len(v)
		}
	}
	if !more {
		return fs
	}
	return merge(out)
}

// minSpread is the shortest value spread finds again: what redact matches
// a value known before at (minKnown), so a short number or a name's
// first word isn't found all over a text.
const minSpread = 8

// merge puts a long text's spans from its pieces together: spans that
// overlap (one found in two pieces, or cut by a piece's end in one and
// whole in the next) become one, its label the longer's, and spans of one
// label that touch become one. Sorted, with none twice.
func merge(fs []redact.Found) []redact.Found {
	sort.Slice(fs, func(i, j int) bool {
		if fs[i].Start != fs[j].Start {
			return fs[i].Start < fs[j].Start
		}
		return fs[i].End > fs[j].End
	})
	var out []redact.Found
	for _, f := range fs {
		if n := len(out); n > 0 {
			last := &out[n-1]
			if f.Start < last.End || f.Start == last.End && f.Label == last.Label {
				if f.End-f.Start > last.End-last.Start {
					last.Label = f.Label
				}
				last.End = max(last.End, f.End)
				// as sure as the surer: what either would mask is masked
				last.Score = max(last.Score, f.Score)
				continue
			}
		}
		out = append(out, f)
	}
	return out
}

// missing are what of miss neither got nor the cache has, to ask
// the model about: the texts whole, and the long ones' pieces, each once,
// the last text's first: an agent's history is oldest first, and what is
// new in a request is at its end. They are appended to out; seen is
// emptied and used for which are there already.
func (b *backend) missing(miss []*unread, got map[[32]byte][]redact.Found, seen map[[32]byte]bool, out []unit) []unit {
	clear(seen)
	b.cache.mu.Lock()
	defer b.cache.mu.Unlock()
	ask := func(s string, k [32]byte) {
		if seen[k] {
			return
		}
		seen[k] = true
		if !b.knows(s, k, got) {
			out = append(out, unit{s, k})
		}
	}
	for j := len(miss) - 1; j >= 0; j-- {
		u := miss[j]
		t := u.s
		if u.ps == nil {
			ask(t, u.k)
			continue
		}
		for q := len(u.ps) - 1; q >= 0; q-- {
			p := &u.ps[q]
			ask(t[p.at:p.end], p.sum(t))
		}
	}
	return out
}

// sep is put between joined texts: a paragraph's end, so the model reads
// each as a text of its own.
const sep = "\n\n"

// part is a text or piece in a chunk: s, at at.
type part struct {
	s  string
	at int
}

// join puts texts into chunks, and says where in which each is.
func join(texts []string) (chunks []string, parts [][]part) { return joinAt(texts, chunkSize) }

// joinAt is join, its chunks up to size. A chunk is made at its length:
// grown a text at a time, it was copied once for each text in it.
func joinAt(texts []string, size int) (chunks []string, parts [][]part) {
	for len(texts) > 0 {
		n, of := len(texts[0]), 1
		for of < len(texts) && n+len(sep)+len(texts[of]) <= size {
			n += len(sep) + len(texts[of])
			of++
		}
		chunk, ps := texts[0], []part{{texts[0], 0}}
		if of > 1 {
			var b strings.Builder
			b.Grow(n)
			b.WriteString(texts[0])
			for _, t := range texts[1:of] {
				b.WriteString(sep)
				ps = append(ps, part{t, b.Len()})
				b.WriteString(t)
			}
			chunk = b.String()
		}
		chunks, parts, texts = append(chunks, chunk), append(parts, ps), texts[of:]
	}
	return chunks, parts
}

// within are the spans of fs inside [a, b), made relative to a; one that
// runs past either end, over into the text beside it, is cut at the end.
func within(fs []redact.Found, a, b int) []redact.Found {
	var out []redact.Found
	for _, f := range fs {
		s, e := max(f.Start, a), min(f.End, b)
		if s < e {
			out = append(out, redact.Found{Start: s - a, End: e - a, Label: f.Label, Score: f.Score})
		}
	}
	return out
}

// foundMax is how many texts, and pieces of long ones, each model's cache
// holds the finds of. It has to hold every text of the conversations going
// on at once: redact asks about all of them again every ten minutes
// (cleanFor), one conversation after another, so once they don't fit, what
// was dropped is what is asked for next. Eight agents near a million tokens
// each (3.5 MB a request) are 27,000 entries, measured. With room for
// 20,000, which this was, a conversation's whole history was unread again
// from one such walk to the next: 27% of all the model read then was text
// it had read before, and 64% where the user turned the model on, which
// reads all of a request. 50,000 is fourteen such agents. Full, the cache
// is 2.7 MB beside the finds (TestFullCacheObjects), and those some 2 MB
// more, packed (TestFullCacheSpansAreSmall).
const foundMax = 50000

// cache keeps what was found in the texts seen last, by their hashes.
var cache = newLRU(foundMax)

type lru struct {
	mu  sync.Mutex
	max int
	// slots hold the entries, newest to oldest through prev and next (at
	// head and tail). A list of its own object per entry, and a map of
	// pointers to them, gave the GC two objects an entry to mark and the
	// map to scan, ~40,000 objects for a full cache; a slot is a place in
	// a page, and pages hold no pointers at all. A page is made once the
	// one before is full: nothing is copied and at most one is part empty.
	slots []*slotPage
	n     int32 // how many slots hold an entry, the first n
	// at finds a hash's slot: an open table of slot numbers, one more
	// than each, 0 for none, that looks at the hashes in the slots. A map
	// held every hash a second time. Its length is a power of two.
	at []int32
	// finds are the spans of the entries that have any, by slot.find less
	// one; none is the places in it that are free.
	finds []packed
	none  []int32
	// labels are the names the spans have, each by its place (pack).
	labels     []string
	head, tail int32 // the newest and oldest slot, -1 with none
	// fresh is what put learned since the cache file was last written,
	// all the next write adds to the file (saveCache); lost is that more
	// than max were, or one was taken back, and the whole file is
	// written instead.
	fresh map[[32]byte]struct{}
	lost  bool
	// filed is how many entries the cache file holds, and where is about
	// how many it held before each slot's entry was last written, in
	// steps of c.step(). Only the file's last max are read at the next
	// start, whatever was in use: one asked for again that is getting far
	// from the end is written once more (used).
	filed int
	where []uint8
}

// slot is an entry in the cache: its hash, its spans (lru.finds), and the
// slots of the entries used just before (prev) and after (next) it, -1 at
// either end.
type slot struct {
	k          [32]byte
	find       int32
	prev, next int32
}

const slotsAPage = 512

type slotPage [slotsAPage]slot

func newLRU(n int) *lru { return &lru{max: n, head: -1, tail: -1} }

// len is how many entries c holds.
func (c *lru) len() int { return int(c.n) }

// slot is slot i.
func (c *lru) slot(i int32) *slot { return &c.slots[i/slotsAPage][i%slotsAPage] }

// home is where the search for k starts in c.at: k is a hash, any bits of
// it will do.
func (c *lru) home(k *[32]byte) uint32 {
	return binary.LittleEndian.Uint32(k[:]) & uint32(len(c.at)-1)
}

// find is k's slot, and false when c has none.
func (c *lru) find(k [32]byte) (int32, bool) {
	if len(c.at) == 0 {
		return 0, false
	}
	for p := c.home(&k); ; p = (p + 1) & uint32(len(c.at)-1) {
		i := c.at[p] - 1
		if i < 0 {
			return 0, false
		}
		if c.slot(i).k == k {
			return i, true
		}
	}
}

// index puts slot i, whose hash is in none, in c.at.
func (c *lru) index(i int32) {
	p := c.home(&c.slot(i).k)
	for c.at[p] != 0 {
		p = (p + 1) & uint32(len(c.at)-1)
	}
	c.at[p] = i + 1
}

// unindex takes slot i out of c.at, and moves what was put past it back,
// so that no search ends before what it looks for.
func (c *lru) unindex(i int32) {
	mask := uint32(len(c.at) - 1)
	p := c.home(&c.slot(i).k)
	for c.at[p] != i+1 {
		p = (p + 1) & mask
	}
	for q := (p + 1) & mask; c.at[q] != 0; q = (q + 1) & mask {
		// what is at q may move to p unless its search starts after p
		if h := c.home(&c.slot(c.at[q] - 1).k); (q-h)&mask >= (q-p)&mask {
			c.at[p] = c.at[q]
			p = q
		}
	}
	c.at[p] = 0
}

// foundIn are slot s's spans.
func (c *lru) foundIn(s *slot) packed {
	if s.find == 0 {
		return ""
	}
	return c.finds[s.find-1]
}

// setFound makes fs slot s's spans.
func (c *lru) setFound(s *slot, p packed) {
	switch {
	case p == "":
		if s.find != 0 {
			c.finds[s.find-1] = ""
			c.none = append(c.none, s.find)
			s.find = 0
		}
	case s.find != 0:
		c.finds[s.find-1] = p
	case len(c.none) > 0:
		s.find = c.none[len(c.none)-1]
		c.none = c.none[:len(c.none)-1]
		c.finds[s.find-1] = p
	default:
		c.finds = append(c.finds, p)
		s.find = int32(len(c.finds))
	}
}

// reset forgets every entry.
func (c *lru) reset() {
	c.slots, c.at, c.finds, c.none, c.labels, c.where = nil, nil, nil, nil, nil, nil
	c.n, c.head, c.tail, c.filed = 0, -1, -1, 0
}

// oldestFirst calls f with each entry, from the one used longest ago.
func (c *lru) oldestFirst(f func(*slot)) {
	for i := c.tail; i >= 0; i = c.slot(i).prev {
		f(c.slot(i))
	}
}

// unlink takes slot i out of the order.
func (c *lru) unlink(i int32) {
	s := c.slot(i)
	if s.prev >= 0 {
		c.slot(s.prev).next = s.next
	} else {
		c.head = s.next
	}
	if s.next >= 0 {
		c.slot(s.next).prev = s.prev
	} else {
		c.tail = s.prev
	}
}

// toFront makes slot i, out of the order, the newest.
func (c *lru) toFront(i int32) {
	s := c.slot(i)
	s.prev, s.next = -1, c.head
	if c.head >= 0 {
		c.slot(c.head).prev = i
	}
	c.head = i
	if c.tail < 0 {
		c.tail = i
	}
}

// learnt notes k for the next write of the cache file.
func (c *lru) learnt(k [32]byte) {
	if c.lost {
		return
	}
	if len(c.fresh) >= c.max {
		c.fresh, c.lost = nil, true
		return
	}
	if c.fresh == nil {
		c.fresh = map[[32]byte]struct{}{}
	}
	c.fresh[k] = struct{}{}
}

// inside is what c has of a text of size bytes whose hash is k: false for
// nothing, and for spans that aren't in it.
func (c *lru) inside(k [32]byte, size int) ([]redact.Found, bool) {
	p, ok := c.used(k)
	if !ok || !c.within(p, size) {
		return nil, false
	}
	return c.spans(p), true
}

// knows is inside for a caller that asks no more than whether.
func (c *lru) knows(k [32]byte, size int) bool {
	p, ok := c.used(k)
	return ok && c.within(p, size)
}

// used is the spans c has for k, which is then the entry used last.
func (c *lru) used(k [32]byte) (packed, bool) {
	i, ok := c.find(k)
	if !ok {
		return "", false
	}
	if i != c.head {
		c.unlink(i)
		c.toFront(i)
	}
	if c.filed-int(c.where[i])*c.step() > c.max/2 {
		c.learnt(k)
		c.where[i] = c.end()
	}
	return c.foundIn(c.slot(i)), true
}

// step is how many of the file's entries one step of where is: a byte
// tells any place in it, and it holds half as many again as c does at most
// (roomFor).
func (c *lru) step() int { return c.max*3/2/math.MaxUint8 + 1 }

// end is where for an entry written after all the file holds.
func (c *lru) end() uint8 { return uint8(min(c.filed/c.step(), math.MaxUint8)) }

// filedWhole notes that the file is what c holds, oldest first.
func (c *lru) filedWhole() {
	c.filed = 0
	for i := c.tail; i >= 0; i = c.slot(i).prev {
		c.where[i] = c.end()
		c.filed++
	}
}

func (c *lru) put(k [32]byte, fs []redact.Found) {
	p := packed(c.pack(nil, fs))
	if i, ok := c.find(k); ok && c.foundIn(c.slot(i)) == p {
		c.used(k) // nothing learnt: used once more
		return
	}
	c.learnt(k)
	c.place(k, p)
}

// place is put for what the cache file holds already (loadCache).
func (c *lru) place(k [32]byte, p packed) {
	if i, ok := c.find(k); ok {
		if i != c.head {
			c.unlink(i)
			c.toFront(i)
		}
		c.setFound(c.slot(i), p)
		c.where[i] = c.end()
		return
	}
	if c.max <= 0 {
		return
	}
	var i int32
	if c.len() < c.max {
		i = c.n
		if c.n++; int(c.n) > len(c.slots)*slotsAPage {
			c.slots = append(c.slots, new(slotPage))
			c.where = append(c.where, make([]uint8, slotsAPage)...)
		}
		// at most 7 places in 8 are taken, so that a search is short
		if int(c.n) > len(c.at)/8*7 {
			c.at = make([]int32, max(64, 2*len(c.at)))
			for j := range i {
				c.index(j)
			}
		}
	} else {
		// full: the oldest entry's slot is the new one's
		i = c.tail
		c.unlink(i)
		c.unindex(i)
	}
	s := c.slot(i)
	s.k = k
	c.setFound(s, p)
	c.where[i] = c.end()
	c.toFront(i)
	c.index(i)
}
