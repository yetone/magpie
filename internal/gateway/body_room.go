package gateway

import (
	"context"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// bodyRoom bounds the decoded request bytes the gateway serves at once.
// One request's limit (defaultBodyLimit) bounds no sum: each body is held
// while its request is served, with what is made from it, the model
// rewritten, a translation to Chat, a plugin's base64 line, several times
// its size. On a 2 GiB server Codex turns of ~45 MiB, one after another
// and side by side, held the Go heap at ~500 MiB and the plugin host at
// ~500 MiB, into swap (jihuayu, #4004).
//
// A body of bodyRoomFree or more takes room for its size until its
// request ends. With too little left it waits its turn, first come first
// served, for requests to end, bodyRoomWait at most, and is answered 503
// with the provider not asked. A body bigger than the whole room runs
// alone. Small bodies, an agent's ordinary turns, pass without counting.
type bodyRoomT struct {
	mu sync.Mutex
	// room is the most held at once; 0 no bound. sized says room was set.
	room  int64
	why   string
	sized bool
	held  int64
	// by is what each request being served holds, by its context's Done,
	// which a context made of it with a value shares: a body read twice in
	// one request, or grown on its way (previousResponse), takes its room
	// once
	by    map[<-chan struct{}]int64
	queue []*bodyWaiter
}

type bodyWaiter struct {
	ctx context.Context
	n   int64
	in  chan struct{} // closed when let in
}

var bodyRoom = &bodyRoomT{}

// bodyRoomFree is the size a body takes room from; smaller ones pass.
const bodyRoomFree = 1 << 20

// bodyRoomWait is how long a body waits for room before its request is
// answered 503: within unroutedMost, which the wait counts toward
// (noteWait), so the answer says why.
var bodyRoomWait = 100 * time.Second

// bodyRoomFloor is the least room, however small the machine.
const bodyRoomFloor = 64 << 20

// bodyRoomSize is a thirty-second of what magpie's processes may use
// (memLimit on Linux, the computer's memory elsewhere), bodyRoomFloor at
// least: a 44 MiB Responses turn sent on as Chat peaked at ~700 MiB of Go
// heap on its way, garbage not yet collected included, and a plugin's host
// holds more. Where neither is known there is no bound: a limit not known
// is not a small one.
func bodyRoomSize() (int64, string) {
	limit, why := memLimit(memGOOS, memRoot)
	if limit <= 0 && memOwn() {
		limit, why = proc.MemTotal(), "the computer's memory"
	}
	if limit <= 0 {
		return 0, ""
	}
	return max(limit/32, bodyRoomFloor), fmt.Sprintf("a thirty-second of %d MiB (%s)", limit>>20, why)
}

// bodyFull is the error of a body that found no room in bodyRoomWait.
type bodyFull struct {
	n, held, room int64
	why           string
	waited        time.Duration
}

func (e *bodyFull) Error() string {
	return fmt.Sprintf("magpie is serving %d MiB of request bodies at once, as much as it holds (%d MiB, %s), "+
		"and none of them ended within %s to make room for this %d MiB one; the provider was not asked",
		e.held>>20, e.room>>20, e.why, e.waited, e.n>>20)
}

// take holds n bytes of room for the request ctx belongs to until ctx is
// done, waiting its turn for it. A request takes it on its Content-Length
// before its body is read, so the ones waiting don't hold theirs, and
// again on the body read, for what that is over the first: a compressed
// body, or one of many small values (bodyCost). It waits for that ahead of
// the ones holding nothing. A ctx that is never done (a caller's own) takes
// nothing, since nothing would give it back.
func (b *bodyRoomT) take(ctx context.Context, n int64) error {
	if n < bodyRoomFree || ctx.Done() == nil {
		return nil
	}
	b.mu.Lock()
	if !b.sized {
		b.sized = true
		b.room, b.why = bodyRoomSize()
	}
	if b.room <= 0 || b.by[ctx.Done()] >= n {
		b.mu.Unlock()
		return nil
	}
	w := &bodyWaiter{ctx: ctx, n: n, in: make(chan struct{})}
	at := len(b.queue)
	if b.by[ctx.Done()] > 0 {
		at = 0
		for at < len(b.queue) && b.by[b.queue[at].ctx.Done()] > 0 {
			at++
		}
	}
	b.queue = slices.Insert(b.queue, at, w)
	b.letIn()
	held, room, why := b.held, b.room, b.why
	b.mu.Unlock()
	select {
	case <-w.in:
		return nil
	default:
	}
	start := time.Now()
	log.Printf("gateway: a %d MiB request body waits for room: %d MiB of %d MiB held (%s)", n>>20, held>>20, room>>20, why)
	defer noteWait(ctx, "body room")()
	timer := time.NewTimer(bodyRoomWait)
	defer timer.Stop()
	var err error
	select {
	case <-w.in:
		return nil
	case <-ctx.Done():
		err = ctx.Err()
	case <-timer.C:
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	select {
	case <-w.in:
		return nil // let in as it gave up: it holds the room, and ctx gives it back
	default:
	}
	b.queue = slices.DeleteFunc(b.queue, func(q *bodyWaiter) bool { return q == w })
	b.letIn() // one ahead gone may let the next in
	if err != nil {
		return err
	}
	return &bodyFull{n: n, held: b.held, room: b.room, why: b.why, waited: time.Since(start).Round(time.Second)}
}

// letIn lets in, in order, each waiter there is room for: one bigger than
// the room when nothing is held but by requests that wait for more, which
// would wait for each other. b.mu is held.
func (b *bodyRoomT) letIn() {
	for len(b.queue) > 0 {
		w := b.queue[0]
		serving := b.held
		for _, q := range b.queue {
			serving -= b.by[q.ctx.Done()]
		}
		mine := b.by[w.ctx.Done()]
		if serving > 0 && b.held-mine+w.n > b.room {
			return
		}
		b.queue = b.queue[1:]
		if b.by == nil {
			b.by = map[<-chan struct{}]int64{}
		}
		b.held += w.n - mine
		b.by[w.ctx.Done()] = w.n
		close(w.in)
		ctx := w.ctx
		context.AfterFunc(ctx, func() { b.give(ctx) })
	}
}

// give returns what ctx's request held.
func (b *bodyRoomT) give(ctx context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held -= b.by[ctx.Done()]
	delete(b.by, ctx.Done())
	b.letIn()
}
