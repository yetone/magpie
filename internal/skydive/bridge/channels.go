package bridge

import (
	"encoding/binary"
	"errors"
	"io"
	"iter"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/sctp"
)

const (
	// maxMessage is the longest message taken on; what an end takes is
	// said in its description, which the other has.
	maxMessage = 16 << 20
	// behind is how much waits for an end that is slower than the other.
	behind = 1 << 20
	// aside is how much of a Message.Stream waits to go out: what else is
	// said waits behind it.
	aside = 64 << 10
	// most is how many channels a session has at once. A client opens one;
	// each is a buffer and what reads it, and an end could open 65535.
	most = 16
)

// The messages that open a channel (RFC 8832), by their first byte.
const (
	dcepAck  = 2
	dcepOpen = 3
)

// channels are the data channels open, each a stream of the client's and
// one of ChatGPT's with the same number.
type channels struct {
	mu   sync.Mutex
	on   map[uint16]*channel
	from [2]sync.WaitGroup // what reads the client's, and ChatGPT's
}

type channel struct {
	client, far *sctp.Stream
	done        chan struct{} // both ways are over
	told        atomic.Bool   // the client is told it is open, by the Bridge

	mu    sync.Mutex
	label string
}

// errChannels ends a session of more channels than most.
const errChannels = "it opened too many channels"

// accept takes the channels e opens, until e has left: one that says so
// here may not say it again below.
func (b *Bridge) accept(e *end) {
	for {
		s, err := e.assoc.AcceptStream()
		if err != nil {
			b.over(e, errLeft)
			return
		}
		if b.alone {
			b.take(s)
		} else {
			b.pair(e, s)
		}
	}
}

// pair has s, one of e's, go on to the other end.
func (b *Bridge) pair(e *end, s *sctp.Stream) {
	c := &b.channels
	id := s.StreamIdentifier()
	c.mu.Lock()
	defer c.mu.Unlock()
	if ch := c.on[id]; ch != nil {
		if ch.client == s || ch.far == s {
			return // the other end's, answered
		}
		// its number is used again: the one before is over in a moment
		c.mu.Unlock()
		select {
		case <-ch.done:
		case <-time.After(2 * time.Second):
		case <-b.ctx.Done():
		}
		c.mu.Lock()
	}
	if len(c.on) >= most {
		_ = s.Close()
		b.end(nil, errChannels)
		return
	}
	other := &b.client
	if e == other {
		other = &b.far
	}
	t, err := other.assoc.OpenStream(id, sctp.PayloadTypeWebRTCBinary)
	if err != nil {
		_ = s.Close()
		return
	}
	ch := &channel{client: s, far: t, done: make(chan struct{})}
	if e == &b.far {
		ch.client, ch.far = t, s
	}
	if c.on == nil {
		c.on = map[uint16]*channel{}
	}
	c.on[id] = ch
	var both sync.WaitGroup
	both.Add(2)
	c.from[0].Add(1)
	c.from[1].Add(1)
	b.wg.Go(func() { defer both.Done(); defer c.from[0].Done(); b.tell(ch, true) })
	b.wg.Go(func() { defer both.Done(); defer c.from[1].Done(); b.tell(ch, false) })
	b.wg.Go(func() {
		both.Wait()
		c.mu.Lock()
		if c.on[id] == ch {
			delete(c.on, id)
		}
		c.mu.Unlock()
		close(ch.done)
	})
}

// tell takes the messages of one end on ch to the other until it closes
// the channel, which it then is to the other too.
func (b *Bridge) tell(ch *channel, up bool) {
	from, to := ch.far, ch.client
	if up {
		from, to = to, from
	}
	defer to.Close()
	stream := func(l iter.Seq[[]byte]) {
		b.wg.Go(func() {
			for p := range l {
				for from.BufferedAmount() > aside {
					if !pause(b.ctx, 5*time.Millisecond) {
						return
					}
				}
				if _, err := from.WriteSCTP(p, sctp.PayloadTypeWebRTCBinary); err != nil {
					return
				}
			}
		})
	}
	buf, acked := make([]byte, 64<<10), false
	for {
		n, kind, err := from.ReadSCTP(buf)
		if errors.Is(err, io.ErrShortBuffer) && len(buf) < maxMessage {
			buf = make([]byte, 2*len(buf))
			continue
		}
		if err != nil {
			return
		}
		p := buf[:n]
		switch kind {
		case sctp.PayloadTypeWebRTCDCEP:
			ch.opened(p)
			// What the client says goes after this in order either way, so
			// it needn't wait for ChatGPT to say the channel is open.
			if up && !acked && len(p) >= 12 && p[0] == dcepOpen && p[1] == 0 {
				acked = true
				ch.told.Store(true)
				if _, err := from.WriteSCTP([]byte{dcepAck}, kind); err != nil {
					return
				}
			} else if !up && len(p) > 0 && p[0] == dcepAck && ch.told.Swap(false) {
				continue
			}
		case sctp.PayloadTypeWebRTCString, sctp.PayloadTypeWebRTCBinary:
			if b.o.Message != nil {
				on, back := b.o.Message(Message{Up: up, Channel: ch.name(), Text: kind == sctp.PayloadTypeWebRTCString, Data: append([]byte(nil), p...), Stream: stream})
				if len(back) > 0 && !b.answer(from, back, kind) {
					return
				}
				if p = on; len(p) == 0 {
					continue
				}
			}
		}
		for to.BufferedAmount() > behind {
			if !pause(b.ctx, 5*time.Millisecond) {
				return
			}
		}
		if _, err := to.WriteSCTP(p, kind); err != nil {
			return
		}
	}
}

// answer writes back to the end that said something, once it has taken most
// of what it was told before: nothing more of its is read until then, so one
// that takes nothing can't have answers pile up here.
func (b *Bridge) answer(to *sctp.Stream, back []byte, kind sctp.PayloadProtocolIdentifier) bool {
	for to.BufferedAmount() > behind {
		if !pause(b.ctx, 5*time.Millisecond) {
			return false
		}
	}
	_, err := to.WriteSCTP(back, kind)
	return err == nil
}

// say tells the client msg on each channel, as if the model's side had.
func (c *channels) say(msg []byte) {
	if len(msg) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ch := range c.on {
		_, _ = ch.client.WriteSCTP(msg, sctp.PayloadTypeWebRTCString)
	}
}

func (ch *channel) name() string {
	ch.mu.Lock()
	defer ch.mu.Unlock()
	return ch.label
}

// opened reads the message that opens a channel (RFC 8832), which says how
// its messages are to be sent, by the Bridge too.
func (ch *channel) opened(p []byte) {
	if len(p) < 12 || p[0] != dcepOpen {
		return
	}
	if n := int(binary.BigEndian.Uint16(p[8:])); len(p) >= 12+n {
		ch.mu.Lock()
		ch.label = string(p[12 : 12+n])
		ch.mu.Unlock()
	}
	how := sctp.ReliabilityTypeReliable
	switch p[1] & 0x7f {
	case 1:
		how = sctp.ReliabilityTypeRexmit
	case 2:
		how = sctp.ReliabilityTypeTimed
	}
	for _, s := range []*sctp.Stream{ch.client, ch.far} {
		if s == nil {
			continue
		}
		s.SetReliabilityParams(p[1]&0x80 != 0, how, binary.BigEndian.Uint32(p[4:]))
	}
}

// drained waits until all the end that left had said is on its way to the
// other, d at most.
func (c *channels) drained(client bool, d time.Duration) {
	n := 1
	if client {
		n = 0
	}
	done := make(chan struct{})
	go func() { c.from[n].Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
	}
}
