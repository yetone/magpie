package bridge

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/sctp"
)

// takes is the longest message a client is told it may send a Host. The
// channel of one that sends a longer is closed.
const takes = 256 << 10

// Host answers the client's offer itself and starts the session, which has
// no far end: what the client says on its channels goes to o.Message, whose
// back is what it is told at once, and Say tells it anything else. Its
// sound goes to o.Sound, if there is one. No picture is taken, and neither
// is sent.
func Host(offer string, o Options) (*Bridge, string, error) {
	b, err := newBridge(offer, o)
	if err != nil {
		return nil, "", err
	}
	b.alone = true
	cands, err := b.openDoors()
	if err != nil {
		b.Close()
		return nil, "", err
	}
	starts := b.theirs.setup != "active"
	answer, voice := hosted(offer, b.me, cands, starts, o.Sound != nil)
	var media *crossing
	if len(voice) > 0 {
		b.up.hear = func(p *rtp.Packet) {
			if slices.Contains(voice, p.PayloadType) {
				o.Sound(p.SequenceNumber, p.Timestamp, p.Payload)
			}
		}
		media = &b.up
	}
	b.answerDoors(media)
	b.begun.Store(true)
	b.wg.Go(b.watch)
	b.wg.Go(func() {
		if err := b.joinClient(starts); err != nil {
			b.over(&b.client, notThere(err))
		}
	})
	return b, answer, nil
}

func (b *Bridge) joinClient(starts bool) error {
	ctx, cancel := context.WithTimeout(b.ctx, openWait)
	defer cancel()
	if _, err := b.client.agent.Accept(ctx, b.theirs.ufrag, b.theirs.pwd); err != nil {
		return err
	}
	b.client.follow()
	open, _, err := b.client.secure(ctx, b.cert, b.theirs, starts)
	if err != nil {
		return err
	}
	if b.up.hear != nil {
		b.up.ready(open, nil)
	}
	if err := b.client.associate(ctx, b, nil); err != nil {
		return err
	}
	b.opened.Store(int64(max(time.Since(b.start), 1)))
	b.wg.Go(func() { b.accept(&b.client) })
	return nil
}

// Say tells the client msg on the channel called name, after what it was
// told before. It waits while the client is slow to take what it has.
func (b *Bridge) Say(name string, msg []byte) error {
	c := &b.channels
	c.mu.Lock()
	var to *sctp.Stream
	for _, ch := range c.on {
		if ch.name() == name {
			to = ch.client
		}
	}
	c.mu.Unlock()
	if to == nil {
		return net.ErrClosed
	}
	for to.BufferedAmount() > behind {
		if !pause(b.ctx, 5*time.Millisecond) {
			return net.ErrClosed
		}
	}
	_, err := to.WriteSCTP(msg, sctp.PayloadTypeWebRTCString)
	return err
}

// End ends the session for why, once the client has what it was told. It
// returns at once, so what the Bridge calls may call it.
func (b *Bridge) End(why string) { b.end(nil, why) }

// take has s, a stream the client opened, be heard here.
func (b *Bridge) take(s *sctp.Stream) {
	c, id := &b.channels, s.StreamIdentifier()
	ch := &channel{client: s, done: make(chan struct{})}
	c.mu.Lock()
	if len(c.on) >= most {
		c.mu.Unlock()
		_ = s.Close()
		b.end(nil, errChannels)
		return
	}
	if c.on == nil {
		c.on = map[uint16]*channel{}
	}
	c.on[id] = ch
	c.mu.Unlock()
	c.from[0].Add(1)
	b.wg.Go(func() {
		defer func() {
			_ = s.Close()
			c.mu.Lock()
			if c.on[id] == ch {
				delete(c.on, id)
			}
			c.mu.Unlock()
			close(ch.done)
			c.from[0].Done()
		}()
		b.listenTo(ch)
	})
}

// listenTo gives the client's messages on ch to o.Message until it closes
// the channel.
func (b *Bridge) listenTo(ch *channel) {
	buf, opened := make([]byte, 64<<10), false
	for {
		n, kind, err := ch.client.ReadSCTP(buf)
		if errors.Is(err, io.ErrShortBuffer) && len(buf) < takes {
			buf = make([]byte, 2*len(buf))
			continue
		}
		if err != nil {
			return
		}
		p := buf[:n]
		switch kind {
		case sctp.PayloadTypeWebRTCDCEP:
			if opened || len(p) < 12 || p[0] != dcepOpen || len(p) < 12+int(binary.BigEndian.Uint16(p[8:])) {
				continue
			}
			opened = true
			ch.opened(p)
			if _, err := ch.client.WriteSCTP([]byte{dcepAck}, sctp.PayloadTypeWebRTCDCEP); err != nil {
				return
			}
			if b.o.Opened != nil {
				b.o.Opened(ch.name())
			}
		case sctp.PayloadTypeWebRTCString, sctp.PayloadTypeWebRTCBinary:
			if b.o.Message == nil {
				continue
			}
			_, back := b.o.Message(Message{Up: true, Channel: ch.name(), Text: kind == sctp.PayloadTypeWebRTCString, Data: append([]byte(nil), p...)})
			if len(back) > 0 && !b.answer(ch.client, back, kind) {
				return
			}
		}
	}
}

// hosted is the answer to offer of one that takes its data channel and,
// with sound, the first voice it sends, reached at cands; voice is what
// packets of that are marked with. Any other sound and the picture are put
// on hold rather than refused, so that the transport all share stays the
// first section's.
func hosted(offer string, me party, cands []string, starts, sound bool) (answer string, voice []uint8) {
	parts, end := sections(offer)
	setup := "passive"
	if starts {
		setup = "active"
	}
	out := []string{"v=0", "o=- 1 1 IN IP4 127.0.0.1", "s=-", "t=0 0"}
	for _, l := range parts[0].lines {
		if strings.HasPrefix(l, "a=group:BUNDLE") {
			mids := []string{"a=group:BUNDLE"}
			for _, s := range parts[1:] {
				if mid := s.value("mid"); mid != "" && !s.refused() {
					mids = append(mids, mid)
				}
			}
			out = append(out, strings.Join(mids, " "))
			break
		}
	}
	for _, s := range parts[1:] {
		f := strings.Fields(s.media)
		if s.refused() {
			out = append(out, s.media, "c=IN IP4 0.0.0.0", "a=inactive")
			if mid := s.value("mid"); mid != "" {
				out = append(out, "a=mid:"+mid)
			}
			continue
		}
		f[1] = "9"
		var opus []string
		if sound && voice == nil {
			if opus = s.opus(); opus != nil {
				f = append(f[:3], opus...)
				for _, t := range opus {
					n, _ := strconv.ParseUint(t, 10, 7)
					voice = append(voice, uint8(n))
				}
			}
		}
		out = append(out, strings.Join(f, " "), "c=IN IP4 0.0.0.0")
		for _, l := range s.lines {
			name, v, _ := strings.Cut(strings.TrimPrefix(l, "a="), ":")
			switch name {
			case "mid", "rtcp-mux", "rtcp-rsize":
				out = append(out, l)
			case "rtpmap", "fmtp", "rtcp-fb":
				// of a voice that is taken, Opus is all there is, and
				// nothing is reported of how it came
				of, _, _ := strings.Cut(v, " ")
				if opus == nil || name != "rtcp-fb" && slices.Contains(opus, of) {
					out = append(out, l)
				}
			}
		}
		if f[0] == "m=application" {
			out = append(out, "a=sctp-port:5000", fmt.Sprintf("a=max-message-size:%d", takes))
		} else if opus != nil {
			out = append(out, "a=recvonly")
		} else {
			out = append(out, "a=inactive")
		}
		out = append(out, "a=setup:"+setup, "a=ice-ufrag:"+me.ufrag, "a=ice-pwd:"+me.pwd,
			"a=fingerprint:sha-256 "+strings.ToUpper(me.print))
		for _, c := range cands {
			out = append(out, "a=candidate:"+c)
		}
		if len(cands) > 0 {
			out = append(out, "a=end-of-candidates")
		}
		cands = nil // the first section stands for all bundled with it
	}
	return strings.Join(out, end) + end, voice
}

// opus are the payload types s, a section of an offer, may send Opus as;
// nil when it is no sound, or sends none.
func (s section) opus() (types []string) {
	f := strings.Fields(s.media)
	if len(f) < 4 || f[0] != "m=audio" || s.has("recvonly") || s.has("inactive") {
		return nil
	}
	for _, l := range s.lines {
		v, ok := strings.CutPrefix(l, "a=rtpmap:")
		of, codec, _ := strings.Cut(v, " ")
		if n, err := strconv.ParseUint(of, 10, 7); !ok || err != nil || n > 127 || !slices.Contains(f[3:], of) {
			continue
		}
		if name, _, _ := strings.Cut(codec, "/"); strings.EqualFold(strings.TrimSpace(name), "opus") {
			types = append(types, of)
		}
	}
	return types
}
