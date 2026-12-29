package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"slices"
	"time"

	"github.com/coder/websocket"
)

// What the Responses sockets hold, all together. An HTTP request's body
// waits for room (bodyRoom) and is let go with its reply, while a socket
// has frames in flight and its last conversations for as long as it is
// open: each was held whatever it came to, by anyone the gateway serves.
// A frame counts from its first byte until its turn is over, and a held
// conversation until it is let go. Over the room, the conversations of
// the sockets that kept theirs the longest ago go first: their clients
// are told the reply isn't found, as for any other, and send the
// conversation whole. A frame there is no room for even so waits a moment
// for some (socketRoomWait), then closes its own socket.

const (
	// socketQueued and socketQueuedBytes are the most a socket holds of
	// what comes during a turn; the rest stays unread until it ends. Codex
	// sends nothing but an interrupt then.
	socketQueued      = 32
	socketQueuedBytes = 64 << 20
	// socketFree is what each socket has of its own, whatever the others
	// hold (bodyRoomFree's twin)
	socketFree = 1 << 20
	// itemCost is what an item of a held conversation takes beside its bytes
	itemCost = 24
)

// errNoRoom ends the reading of a frame the sockets have no room for.
var errNoRoom = errors.New("no room for the frame")

// socketRoomWait is how long a frame waits for room. A turn's own is given
// back just after its reply's last frame went out, so a client that asks
// on at once found it taken.
var socketRoomWait = time.Second

// room is what the sockets hold together at most: two of the largest
// frames, so that one always fits beside another.
func (rs *responsesSocket) room() int64 { return 2 * rs.s.codexLimitOf() }

// take counts n more bytes of a frame of rs, and false when there is no
// room for them.
func (cs *clientSockets) take(rs *responsesSocket, n int64) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if !cs.m[rs] {
		return false // it has ended
	}
	if room := rs.room(); rs.inFlight+n > socketFree && cs.held+n > room {
		if cs.letGo(rs, room-n); cs.held+n > room {
			return false
		}
	}
	rs.inFlight += n
	cs.held += n
	return true
}

// takeSoon is take, asked again until there is room or socketRoomWait is
// over.
func (cs *clientSockets) takeSoon(ctx context.Context, rs *responsesSocket, n int64) bool {
	if cs.take(rs, n) {
		return true
	}
	over := time.NewTimer(socketRoomWait)
	defer over.Stop()
	again := time.NewTicker(10 * time.Millisecond)
	defer again.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-over.C:
			return cs.take(rs, n)
		case <-again.C:
			if cs.take(rs, n) {
				return true
			}
		}
	}
}

// give counts n bytes of rs's frames as gone.
func (cs *clientSockets) give(rs *responsesSocket, n int64) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.m[rs] {
		rs.inFlight -= n
		cs.held -= n
	}
}

// keeps counts what rs holds of its conversations now, and false when
// there is no room for it.
func (cs *clientSockets) keeps(rs *responsesSocket, n int64) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if !cs.m[rs] {
		return false
	}
	cs.held += n - rs.kept
	rs.kept = n
	cs.keeping++
	rs.keptAt = cs.keeping
	if room := rs.room(); cs.held > room {
		if cs.letGo(rs, room); cs.held > room {
			cs.held -= rs.kept
			rs.kept = 0
			return false
		}
	}
	return true
}

// letGo has the sockets but rs that aren't in a turn forget their
// conversations, the ones kept the longest ago first, until no more than
// most is held. cs.mu is held.
func (cs *clientSockets) letGo(rs *responsesSocket, most int64) {
	var idle []*responsesSocket
	for s := range cs.m {
		if s != rs && s.kept > 0 {
			idle = append(idle, s)
		}
	}
	slices.SortFunc(idle, func(a, b *responsesSocket) int { return cmp.Compare(a.keptAt, b.keptAt) })
	for _, s := range idle {
		if cs.held <= most {
			return
		}
		s.mu.Lock()
		if !s.turning {
			s.turns = nil
			cs.held -= s.kept
			s.kept = 0
		}
		s.mu.Unlock()
	}
}

// fits takes n more bytes for a frame that took took so far, and closes
// the socket when there is no room for them.
func (rs *responsesSocket) fits(ctx context.Context, n, took int64) bool {
	if rs.s.sockets.takeSoon(ctx, rs, n) {
		return true
	}
	if ctx.Err() == nil {
		log.Printf("responses socket from %s: closed, no room for a frame of over %d MiB: the sockets hold %d MiB at most",
			rs.o.req.RemoteAddr, took>>20, rs.room()>>20)
	}
	rs.c.Close(websocket.StatusTryAgainLater, "magpie holds as much of its clients' requests as it can; try again")
	return false
}

// read is the next frame, counted as it comes: a compressed one is a
// thousandth of what it reads as. What it took is given back by give.
func (rs *responsesSocket) read(ctx context.Context) (data []byte, took int64, err error) {
	typ, r, err := rs.c.Reader(ctx)
	if err != nil {
		return nil, 0, err
	}
	if typ != websocket.MessageText {
		rs.c.Close(websocket.StatusUnsupportedData, "text frames only")
		return nil, 0, errors.New("binary frame")
	}
	for {
		if len(data) == cap(data) {
			// doubled up to 1 MiB, then by that much or a quarter
			more := max(4<<10, min(cap(data), 1<<20), cap(data)/4)
			if !rs.fits(ctx, int64(more), took) {
				return nil, took, errNoRoom
			}
			took += int64(more)
			grown := make([]byte, len(data), cap(data)+more)
			copy(grown, data)
			data = grown
		}
		n, err := r.Read(data[len(data):cap(data)])
		data = data[:len(data)+n]
		if err == io.EOF {
			// one of many small values takes more than its bytes; of too
			// many it is refused unread (turn)
			if more := bodyCost(data) - took; more > 0 && tooManyValues(data, valuesMost) == nil {
				if !rs.fits(ctx, more, took) {
					return nil, took, errNoRoom
				}
				took += more
			}
			return data, took, nil
		}
		if err != nil {
			return nil, took, err
		}
	}
}

// bytesOf is what items take.
func bytesOf(items []json.RawMessage) int64 {
	n := int64(len(items)) * itemCost
	for _, it := range items {
		n += int64(len(it))
	}
	return n
}

// heldBytes is what turns, the newest last, take together: one that the
// next continues shares its items with it.
func heldBytes(turns []heldTurn) int64 {
	var n int64
	for i, t := range turns {
		if i+1 < len(turns) && len(t.items) > 0 && len(turns[i+1].items) >= len(t.items) {
			// the same bytes, not equal ones: keep copies the headers alone
			next := turns[i+1].items[len(t.items)-1]
			if last := t.items[len(t.items)-1]; len(last) > 0 && len(next) > 0 && &last[0] == &next[0] {
				n += int64(len(t.items)) * itemCost
				continue
			}
		}
		n += bytesOf(t.items)
	}
	return n
}
