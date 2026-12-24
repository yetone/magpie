package bridge

import (
	"sync"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/srtp/v3"
)

// crossing takes the sound and picture packets of one end to the other:
// opened with the keys of the one, sealed with those of the other, in the
// buffer they came in and on the goroutine that read them. Nothing else of
// a packet changes, so what the two ends tell each other of loss, delay
// and rate is about the way between them, as it is with no one there.
//
// With hear set nothing crosses: this is where the sound was going. Each
// packet of it is opened and given to hear, and the rest let go.
type crossing struct {
	to   *end
	hold int // packets kept until the keys are there
	hear func(*rtp.Packet)

	mu         sync.Mutex
	open, seal *srtp.Context
	rtp        rtp.Header
	rtcp       rtcp.Header
	early      [][]byte
	heard      rtp.Packet

	bytes int64
}

// ready gives c its keys, and sends on what came before them.
func (c *crossing) ready(open, seal *srtp.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.open, c.seal = open, seal
	for _, p := range c.early {
		c.cross(p)
	}
	c.early = nil
}

// pass takes p on, and writes over it.
func (c *crossing) pass(p []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open == nil {
		// the end that is up first may send before the keys are here; the
		// first of a picture is what all after it is drawn on
		if len(c.early) < c.hold {
			c.early = append(c.early, append(make([]byte, 0, len(p)+slack), p...))
		}
		return
	}
	c.cross(p)
}

func (c *crossing) cross(p []byte) {
	var err error
	n := len(p)
	report := len(p) > 1 && p[1] >= 192 && p[1] <= 223 // RFC 5761
	if c.hear != nil {
		if report {
			return
		}
		if p, err = c.open.DecryptRTP(p[:0], p, &c.rtp); err == nil && c.heard.Unmarshal(p) == nil {
			c.bytes += int64(n)
			c.hear(&c.heard)
		}
		return
	}
	if report {
		if p, err = c.open.DecryptRTCP(p[:0], p, &c.rtcp); err == nil {
			p, err = c.seal.EncryptRTCP(p[:0], p, &c.rtcp)
		}
	} else if p, err = c.open.DecryptRTP(p[:0], p, &c.rtp); err == nil {
		p, err = c.seal.EncryptRTP(p[:0], p, &c.rtp)
	}
	if err != nil {
		return // not of this session, or broken on the way
	}
	c.bytes += int64(n)
	if w := c.to.to.Load(); w != nil {
		w.send(p)
	}
}

func (c *crossing) carried() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bytes
}
