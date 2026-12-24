package bridge

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/transport/v5/packetio"

	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/skydive/relay"
)

const (
	// packet is room for the largest there is, and slack for what sealing
	// it for the other end adds.
	packet = 64 << 10
	slack  = 64
	// queued is how many packets wait for a TCP connection that is still
	// opening, or slower than what is sent: a full picture's worth. More
	// are dropped, as a network would.
	queued = 512
	// dialWait is how long a TCP connection is given to open.
	dialWait = 10 * time.Second
)

// againAfter is how long a TCP address that failed is left alone.
var againAfter = 2 * time.Second

// way is how packets get to an end: over one socket to one address.
type way struct {
	name string
	send func(p []byte)
}

// checks is a socket as an end's ICE agent has it: what came in on it that
// is ICE's own, and a way to send. The rest never passes the agent, which
// would only copy and queue it.
type checks struct {
	local  *net.UDPAddr
	send   func(p []byte, to netip.AddrPort)
	in     chan check
	closed chan struct{}
	once   sync.Once
}

type check struct {
	p    []byte
	from netip.AddrPort
}

func newChecks(local netip.AddrPort, send func([]byte, netip.AddrPort)) *checks {
	return &checks{local: net.UDPAddrFromAddrPort(local), send: send, in: make(chan check, 64), closed: make(chan struct{})}
}

func (c *checks) took(p []byte, from netip.AddrPort) {
	select {
	case c.in <- check{append([]byte(nil), p...), from}:
	default: // asked again soon
	}
}

func (c *checks) ReadFrom(p []byte) (int, net.Addr, error) {
	select {
	case k := <-c.in:
		return copy(p, k.p), net.UDPAddrFromAddrPort(k.from), nil
	case <-c.closed:
		return 0, nil, net.ErrClosed
	}
}

func (c *checks) WriteTo(p []byte, to net.Addr) (int, error) {
	u, ok := to.(*net.UDPAddr)
	if !ok {
		return 0, net.ErrClosed
	}
	at := u.AddrPort()
	c.send(p, netip.AddrPortFrom(at.Addr().Unmap(), at.Port()))
	return len(p), nil
}

func (c *checks) Close() error        { c.once.Do(func() { close(c.closed) }); return nil }
func (c *checks) LocalAddr() net.Addr { return c.local }

// an agent sets one only as it closes
func (c *checks) SetDeadline(time.Time) error      { return nil }
func (c *checks) SetReadDeadline(time.Time) error  { return nil }
func (c *checks) SetWriteDeadline(time.Time) error { return nil }

// sockets are an agent's, as an ice.UDPMux.
type sockets []*checks

func (s sockets) GetConn(_ string, at net.Addr) (net.PacketConn, error) {
	for _, c := range s {
		if c.local.String() == at.String() {
			return c, nil
		}
	}
	return nil, net.ErrClosed
}

func (s sockets) GetListenAddresses() []net.Addr {
	var out []net.Addr
	for _, c := range s {
		out = append(out, c.local)
	}
	return out
}

func (s sockets) RemoveConnByUfrag(string) {}

func (s sockets) Close() error {
	for _, c := range s {
		c.Close()
	}
	return nil
}

// talk is the socket an end's DTLS has: its packets in, whichever way they
// came, and out by the way the end is reached now.
type talk struct {
	in *packetio.Buffer
	to *atomic.Pointer[way]
}

func newTalk(to *atomic.Pointer[way]) *talk {
	t := &talk{in: packetio.NewBuffer(), to: to}
	t.in.SetLimitSize(4 << 20)
	return t
}

func (t *talk) took(p []byte) { _, _ = t.in.Write(p, nil) }

func (t *talk) ReadFrom(p []byte) (int, net.Addr, error) {
	n, _, err := t.in.Read(p, nil)
	return n, nowhere, err
}

func (t *talk) WriteTo(p []byte, _ net.Addr) (int, error) {
	if w := t.to.Load(); w != nil {
		w.send(p)
	}
	return len(p), nil
}

func (t *talk) Close() error                        { return t.in.Close() }
func (t *talk) LocalAddr() net.Addr                 { return nowhere }
func (t *talk) SetReadDeadline(at time.Time) error  { return t.in.SetReadDeadline(at) }
func (t *talk) SetDeadline(at time.Time) error      { return t.in.SetReadDeadline(at) }
func (t *talk) SetWriteDeadline(at time.Time) error { return nil }

// nowhere is the address DTLS is told: which one a packet takes is ICE's.
var nowhere = &net.UDPAddr{IP: net.IPv4zero}

// door is a socket of this computer's the client reaches it at.
type door struct {
	at   netip.Addr
	conn *net.UDPConn
	*checks
}

func openDoor(at netip.Addr) (*door, error) {
	conn, err := listen(netip.AddrPortFrom(at, 0))
	if err != nil {
		return nil, err
	}
	send := func(p []byte, to netip.AddrPort) {
		if netguard.HeldAddrPort(to) == nil {
			_, _ = conn.WriteToUDPAddrPort(p, to)
		}
	}
	where := conn.LocalAddr().(*net.UDPAddr).AddrPort()
	return &door{at: at, conn: conn, checks: newChecks(netip.AddrPortFrom(where.Addr().Unmap(), where.Port()), send)}, nil
}

func listen(at netip.AddrPort) (*net.UDPConn, error) {
	return listenOn("udp", net.UDPAddrFromAddrPort(at))
}

func listenOn(network string, at *net.UDPAddr) (*net.UDPConn, error) {
	conn, err := net.ListenUDP(network, at)
	if err == nil { // a full picture comes all at once
		_ = conn.SetReadBuffer(1 << 20)
		_ = conn.SetWriteBuffer(1 << 20)
	}
	return conn, err
}

// everywhere is a socket on all of this computer's IPv4 addresses and one on
// all of its IPv6 ones, either nil where there is none. One for both would
// do, but for macOS: it gives such a socket a port that another has on one
// IPv4 address already, and what comes for the port there is the other's.
type everywhere struct{ v4, v6 *net.UDPConn }

func listenEverywhere() (e everywhere, err error) {
	var no error
	e.v4, err = listenOn("udp4", nil)
	if e.v6, no = listenOn("udp6", nil); no == nil {
		return e, nil
	}
	return e, err
}

// to is the socket that reaches a, or nil.
func (e everywhere) to(a netip.Addr) *net.UDPConn {
	if a.Is4() {
		return e.v4
	}
	return e.v6
}

func (e everywhere) each(do func(*net.UDPConn)) {
	for _, c := range []*net.UDPConn{e.v4, e.v6} {
		if c != nil {
			do(c)
		}
	}
}

// receive gives took what comes in on conn until ctx ends. took may write
// over p, and a little past it.
func receive(ctx context.Context, conn *net.UDPConn, took func(p []byte, from netip.AddrPort)) {
	buf := make([]byte, packet+slack)
	for {
		n, from, err := conn.ReadFromUDPAddrPort(buf[:packet])
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			// what came back of a packet sent, on some systems, and not the
			// socket's end
			if !pause(ctx, 10*time.Millisecond) {
				return
			}
			continue
		}
		if n > 0 {
			took(buf[:n], netip.AddrPortFrom(from.Addr().Unmap(), from.Port()))
		}
	}
}

// far is an address the answer says ChatGPT is reached at.
type far struct {
	relay.Far
	// as is the address its ICE agent knows it by. The agent has one
	// socket, and pairs it with UDP addresses alone; which of them are TCP,
	// or behind a proxy, is known here.
	as      netip.AddrPort
	udp     netip.AddrPort
	way     *way
	out, in atomic.Int64

	q       chan *[]byte // of a TCP address
	waiting atomic.Int32 // in q, or not yet written
	mu      sync.Mutex
	running bool
	rested  time.Time // when it may be dialled again
}

// framed are buffers for a packet over TCP, its length before it (RFC 4571).
var framed = sync.Pool{New: func() any { b := make([]byte, 0, 2048); return &b }}

// queue has p go out over TCP, over the connection there is or a new one.
func (b *Bridge) queue(f *far, p []byte) {
	f.mu.Lock()
	if !f.running {
		if b.ctx.Err() != nil || time.Now().Before(f.rested) {
			f.mu.Unlock()
			return
		}
		f.running = true
		b.wg.Go(func() { b.connect(f) })
	}
	f.mu.Unlock()
	buf := framed.Get().(*[]byte)
	*buf = append(binary.BigEndian.AppendUint16((*buf)[:0], uint16(len(p))), p...)
	f.waiting.Add(1)
	select {
	case f.q <- buf:
	default:
		f.waiting.Add(-1)
		framed.Put(buf)
	}
}

// connect opens a TCP connection to f and carries packets over it until
// one end is over. The next packet for f then opens another.
func (b *Bridge) connect(f *far) {
	err := b.stream(f)
	if err != nil && b.ctx.Err() == nil {
		b.failed(f, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(f.q) > 0 {
		framed.Put(<-f.q)
	}
	f.waiting.Store(0)
	f.running, f.rested = false, time.Now().Add(againAfter)
}

func (b *Bridge) stream(f *far) error {
	dial, cancel := context.WithTimeout(b.ctx, dialWait)
	defer cancel()
	open := b.o.Dial
	if open == nil {
		open = func(ctx context.Context, addr string) (net.Conn, error) { return netguard.Dial(nil)(ctx, "tcp", addr) }
	}
	conn, err := open(dial, f.Addr)
	if err != nil {
		return err
	}
	ctx, end := context.WithCancelCause(b.ctx)
	defer end(nil)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()
	b.wg.Go(func() { end(b.framesFrom(f, conn)) })
	w := bufio.NewWriterSize(conn, packet)
	for {
		select {
		case <-ctx.Done():
			if err := context.Cause(ctx); !errors.Is(err, context.Canceled) {
				return err
			}
			return nil
		case p := <-f.q:
			_ = conn.SetWriteDeadline(time.Now().Add(dialWait))
			// all that waits goes at once: a picture is many packets
			n := int32(0)
			for {
				_, err = w.Write(*p)
				framed.Put(p)
				if n++; err != nil || len(f.q) == 0 {
					break
				}
				p = <-f.q
			}
			if err == nil {
				err = w.Flush()
			}
			if err != nil {
				return err
			}
			f.waiting.Add(-n)
		}
	}
}

func (b *Bridge) framesFrom(f *far, conn net.Conn) error {
	in := bufio.NewReaderSize(conn, packet)
	buf := make([]byte, packet+slack)
	for {
		if _, err := io.ReadFull(in, buf[:2]); err != nil {
			return err
		}
		n := int(binary.BigEndian.Uint16(buf))
		if _, err := io.ReadFull(in, buf[:n]); err != nil {
			return err
		}
		if n > 0 {
			b.fromFar(f, buf[:n])
		}
	}
}

// pause waits d; false when ctx ended first.
func pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
