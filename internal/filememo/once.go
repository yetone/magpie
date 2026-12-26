package filememo

import (
	"sync"
	"sync/atomic"
	"time"
)

// turn is moved on as a request begins to hold what was read (Hold), and by
// every Forget and Look: what was looked at in one turn isn't what a
// request begun since, or anything after a write, goes by. mu held.
var turn uint64

// heldTurn is turn while a request holds what was read, 0 while none does.
var heldTurn atomic.Uint64

// moveTurn begins the next turn, mu held.
func moveTurn() {
	turn++
	if holds > 0 {
		heldTurn.Store(turn)
	}
}

// Again has every Once look again, for a change made to what one looks at
// that no Forget told of; files read here are held as they were.
func Again() {
	mu.Lock()
	moveTurn()
	mu.Unlock()
}

// Once keeps the answer of one look at the disk for the rest of a request
// that holds what was read (Hold): a request asked four times over whether
// the plugins had changed and ten times whether a key was the user's own,
// each time stats of the same files. Unlike a file read here, which a
// request beginning meanwhile may take from the one before, it is looked at
// again by each request that begins, so another process's write is seen by
// the next request as it was; and again after a write of magpie's (Forget),
// one seen by Watch (Look), and a second. With no request holding anything
// every Get looks.
type Once[T any] struct {
	mu   sync.Mutex
	turn uint64
	at   time.Duration // when the look began (monoNow)
	key  string
	v    T
}

// Get is look's answer, or the one kept of this turn for key: what the look
// is at (its folder), which another HOME moves.
func (o *Once[T]) Get(key string, look func() T) T {
	t := heldTurn.Load()
	if t == 0 {
		return look()
	}
	now := monoNow()
	o.mu.Lock()
	if o.turn == t && o.key == key && within(now, o.at, heldFor) {
		v := o.v
		o.mu.Unlock()
		return v
	}
	o.mu.Unlock()
	v := look()
	o.mu.Lock()
	// one begun in an earlier turn may end after a later one's
	if o.turn <= t {
		o.turn, o.at, o.key, o.v = t, now, key, v
	}
	o.mu.Unlock()
	return v
}
