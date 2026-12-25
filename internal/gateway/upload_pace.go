package gateway

import (
	"context"
	"time"
)

// How fast a request's body goes up. The time a request takes to write
// (TryNet.Send) doesn't tell: a write ends once the connection's buffers
// have the bytes, on this computer, a local proxy's among them, and they
// go up after it, in what then looks like the vendor's wait. What tells is
// the body itself, once the buffers are full: they take more of it only as
// what they hold goes up, or as the vendor takes it (HTTP/2). So between
// two moments they took more after a wait, equally full at both, the bytes
// they took are what went up, however big they are. A body the buffers
// took whole tells nothing, and nothing is sent to find out.

const (
	// paceWait is how long the connection takes a chunk of the body when
	// its buffers have no room for it; with room it is microseconds
	paceWait = 5 * time.Millisecond
	// paceBytes and paceTime are the least there must be between the first
	// such moment and the last, for a pace to be the way's and not a chunk's
	paceBytes = 256 << 10
	paceTime  = 50 * time.Millisecond
)

// upPace follows one body out, chunk by chunk (stallBody).
type upPace struct {
	n           int64     // its bytes handed to the connection
	at          time.Time // when the last of them were
	first, last upMark    // the first and last time it took them after a wait
}

type upMark struct {
	at time.Time
	n  int64 // the bytes it had by then
}

// took: the connection has all it was handed.
func (b *upPace) took(now time.Time) {
	if b.n == 0 || now.Sub(b.at) < paceWait {
		return
	}
	b.last = upMark{now, b.n}
	if b.first.at.IsZero() {
		b.first = b.last
	}
}

// handed: n more bytes were handed to the connection.
func (b *upPace) handed(n int, now time.Time) {
	b.n += int64(n)
	b.at = now
}

// rate is the body's pace in bytes a second, wrote when it was all
// written; 0 when it doesn't tell.
func (b upPace) rate(wrote time.Time) float64 {
	if b.last.n < b.n {
		b.took(wrote) // its end, if that waited too
	}
	n, over := b.last.n-b.first.n, b.last.at.Sub(b.first.at)
	if n < paceBytes || over < paceTime {
		return 0
	}
	return float64(n) / over.Seconds()
}

type bodyPaceKey struct{}

// withBodyPace has the bodies of ctx's requests followed for nt.
func withBodyPace(ctx context.Context, nt *netTrace) context.Context {
	return context.WithValue(ctx, bodyPaceKey{}, nt)
}

func bodyPaceOf(ctx context.Context) *netTrace {
	nt, _ := ctx.Value(bodyPaceKey{}).(*netTrace)
	return nt
}

// bodyFrom starts over: a body goes out from its first byte.
func (n *netTrace) bodyFrom() {
	if n == nil {
		return
	}
	n.mu.Lock()
	if n.cur.wrote.IsZero() {
		n.up += n.cur.sending() // one given up half sent
	}
	n.cur.body = upPace{}
	n.mu.Unlock()
}

func (n *netTrace) bodyTook() {
	if n == nil {
		return
	}
	now := time.Now()
	n.mu.Lock()
	n.cur.body.took(now)
	n.mu.Unlock()
}

func (n *netTrace) bodyHanded(k int) {
	if n == nil || k <= 0 {
		return
	}
	now := time.Now()
	n.mu.Lock()
	n.cur.body.handed(k, now)
	n.mu.Unlock()
}
