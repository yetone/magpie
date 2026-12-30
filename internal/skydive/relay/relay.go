// Package relay carries a WebRTC session's packets through this computer.
// An answer names the addresses its far side is reached at; Open puts its
// own in their place, each a UDP socket here, and carries what comes in on
// one to the address it stands for, and back.
//
// It carries packets and reads none. The two ends agree on their keys with
// each other (DTLS), over the relay as they would without it, so what is
// said, seen and done stays between them. Package bridge is for a session
// the gateway reads; this one is for those it can't be the far end of.
package relay

import (
	"bufio"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/skydive/contain"
)

const (
	// maxFar and maxAt bound the sockets one session takes: the addresses
	// of the far side carried to, and this computer's it is offered at.
	maxFar = 16
	maxAt  = 6
	// maxFlows is how many of the client's sockets one door serves.
	maxFlows = 16
	// queued is how many packets wait for a way out that is still opening,
	// or slower than the client: a full picture's worth. More are dropped,
	// as a network would.
	queued = 512
	// dialWait is how long a way out is given to open.
	dialWait = 10 * time.Second
)

var (
	// idleAfter is how long after the client's last packet the relay ends.
	// A client that is there sends one every few seconds.
	idleAfter = 45 * time.Second
	// againAfter is how long a way out that failed is left alone.
	againAfter = 2 * time.Second
)

// Options say where a relay is reached, by whom, and how it goes out.
type Options struct {
	// At are this computer's addresses the client is given, best first.
	At []netip.Addr
	// From says whether packets from src are taken at the address at.
	From func(at, src netip.Addr) bool
	// NoUDP has the packets go out over TCP alone, where the far side
	// takes it, since a proxy carries nothing else.
	NoUDP bool
	// Dial opens a TCP connection out; nil dials the address itself.
	Dial func(ctx context.Context, addr string) (net.Conn, error)
	// Keep leaves the far side's own addresses in the answer, behind the
	// relay's, for a client that may not reach this computer over UDP.
	Keep bool
	// Live says whether the session may go on; nil is always. It is asked
	// every Look, 0 for 5s, which is when a client gone is noticed too.
	Live func() bool
	Look time.Duration
	// Ended is told once, when the relay is over.
	Ended func(Stats)
}

// Stats is what a relay carried.
type Stats struct {
	Why      string // it ended
	For      time.Duration
	Out, In  int64  // bytes to the far side, and from it
	Via      string // the way most of them went: "udp 192.0.2.1:3478"
	FarError string // why the last way out that failed did
}

// ErrNoAddress is an answer that names no address a relay can carry to.
var ErrNoAddress = errors.New("the answer names no address to carry to")

// Relay is one session's.
type Relay struct {
	o      Options
	ctx    context.Context
	cancel context.CancelFunc
	doors  []*door
	start  time.Time
	last   atomic.Int64 // when the client's last packet came, since start
	once   sync.Once
	wg     sync.WaitGroup

	mu       sync.Mutex
	carried  map[string]*[2]atomic.Int64 // by far.String: out, in
	farError string
}

// far is an address of the far side's.
type far struct {
	tcp  bool
	addr string // host:port
}

func (f far) String() string {
	if f.tcp {
		return "tcp " + f.addr
	}
	return "udp " + f.addr
}

// candidate is an a=candidate line, as much of it as is needed.
type candidate struct {
	component string
	priority  uint32
	far
}

// readCandidate reads line, an SDP's without its end; ok is false for one
// that isn't a candidate, or that nothing can be sent to.
func readCandidate(line string) (c candidate, ok bool) {
	rest, is := strings.CutPrefix(line, "a=candidate:")
	f := strings.Fields(rest)
	if !is || len(f) < 8 || f[6] != "typ" {
		return c, false
	}
	prio, err := strconv.ParseUint(f[3], 10, 32)
	port, err2 := strconv.ParseUint(f[5], 10, 16)
	if err != nil || err2 != nil || port == 0 {
		return c, false
	}
	c = candidate{component: f[1], priority: uint32(prio), far: far{addr: net.JoinHostPort(f[4], f[5])}}
	switch strings.ToLower(f[2]) {
	case "udp":
		return c, true
	case "tcp":
		c.tcp = true
		for i := 8; i+1 < len(f); i += 2 {
			if f[i] == "tcptype" {
				return c, f[i+1] == "passive" // the others wait for no one
			}
		}
	}
	return c, false
}

// Far is an address an answer names for its far side.
type Far struct {
	TCP      bool
	Addr     string // host:port
	Priority uint32
}

func (f Far) String() string { return far{f.TCP, f.Addr}.String() }

// Reachable are the addresses answer says its far side is reached at, those
// for TCP alone when noUDP is set and there are any.
func Reachable(answer string, noUDP bool) []Far {
	var all, tcp []Far
	seen := map[far]bool{}
	for l := range strings.SplitSeq(answer, "\n") {
		c, ok := readCandidate(strings.TrimRight(l, "\r"))
		if !ok || seen[c.far] || len(all) == maxFar {
			continue
		}
		seen[c.far] = true
		f := Far{c.tcp, c.addr, c.priority}
		if all = append(all, f); c.tcp {
			tcp = append(tcp, f)
		}
	}
	if noUDP && len(tcp) > 0 {
		return tcp
	}
	return all
}

// Open starts a relay for the session answer describes and gives the answer
// to hand the client in its place. It runs until the client is gone, Live
// says no, or Close.
func Open(answer string, o Options) (string, *Relay, error) {
	lines := strings.Split(answer, "\n")
	found := make([]candidate, len(lines))
	tcp := false
	for i, l := range lines {
		if c, ok := readCandidate(strings.TrimRight(l, "\r")); ok {
			found[i], tcp = c, tcp || c.tcp
		}
	}
	at := o.At[:min(len(o.At), maxAt)]
	r := &Relay{o: o, start: time.Now(), carried: map[string]*[2]atomic.Int64{}}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	byFar := map[far][]*door{}
	var out []string
	var failed error
	for i, l := range lines {
		c := found[i]
		if c.addr == "" {
			if !strings.HasPrefix(l, "a=candidate:") || o.Keep {
				out = append(out, l)
			}
			continue
		}
		end := l[len(strings.TrimRight(l, "\r")):]
		if c.tcp || !o.NoUDP || !tcp {
			doors, seen := byFar[c.far]
			if !seen && len(byFar) < maxFar {
				for _, a := range at {
					d, err := r.listen(a, c.far)
					if err != nil {
						failed = err
						continue
					}
					doors = append(doors, d)
				}
				byFar[c.far] = doors
			}
			for n, d := range doors {
				where := d.conn.LocalAddr().(*net.UDPAddr).AddrPort()
				out = append(out, fmt.Sprintf("a=candidate:%d %s udp %d %s %d typ host%s",
					d.id, c.component, max(int64(c.priority)-int64(n)<<8, 1), where.Addr().Unmap(), where.Port(), end))
			}
		}
		if o.Keep {
			out = append(out, behind(l, c.priority))
		}
	}
	if len(r.doors) == 0 {
		r.cancel()
		if failed == nil {
			failed = ErrNoAddress
		}
		return "", nil, failed
	}
	for _, d := range r.doors {
		r.goes(func() { r.serve(d) })
	}
	r.goes(r.watch)
	return strings.Join(out, "\n"), r, nil
}

// behind is the candidate line l with half its priority, so that it is
// taken only where the relay's own can't be.
func behind(l string, priority uint32) string {
	f := strings.SplitN(l, " ", 5)
	if len(f) < 5 {
		return l
	}
	f[3] = strconv.FormatUint(uint64(max(priority/2, 1)), 10)
	return strings.Join(f, " ")
}

// door is a socket of this computer's that stands for one address of the
// far side's.
type door struct {
	id   int
	at   netip.Addr
	to   far
	conn *net.UDPConn

	mu    sync.Mutex
	flows map[netip.AddrPort]chan []byte // by the client's socket
}

func (r *Relay) listen(at netip.Addr, to far) (*door, error) {
	conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(at, 0)))
	if err != nil {
		return nil, err
	}
	// a full picture comes all at once
	_ = conn.SetReadBuffer(1 << 20)
	_ = conn.SetWriteBuffer(1 << 20)
	d := &door{id: len(r.doors) + 1, at: at, to: to, conn: conn, flows: map[netip.AddrPort]chan []byte{}}
	r.doors = append(r.doors, d)
	if r.carried[to.String()] == nil {
		r.carried[to.String()] = &[2]atomic.Int64{}
	}
	return d, nil
}

// serve takes the client's packets at d.
func (r *Relay) serve(d *door) {
	buf := make([]byte, 64<<10)
	for {
		n, src, err := d.conn.ReadFromUDPAddrPort(buf)
		if r.ctx.Err() != nil {
			return
		}
		if err != nil {
			// what came back of a packet sent, on some systems, and not the
			// socket's end
			if !r.pause(10 * time.Millisecond) {
				return
			}
			continue
		}
		src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
		if n == 0 || !r.o.From(d.at, src.Addr()) {
			continue
		}
		r.last.Store(int64(time.Since(r.start)))
		d.mu.Lock()
		q := d.flows[src]
		if q == nil && len(d.flows) < maxFlows {
			q = make(chan []byte, queued)
			d.flows[src] = q
			r.goes(func() { r.carry(d, src, q) })
		}
		d.mu.Unlock()
		if q == nil {
			continue
		}
		select {
		case q <- append([]byte(nil), buf[:n]...):
		default:
		}
	}
}

// carry opens a way out for the client's socket src and carries q through
// it, and what comes back to src, until either ends. The next packet from
// src then opens another.
func (r *Relay) carry(d *door, src netip.AddrPort, q chan []byte) {
	defer func() {
		d.mu.Lock()
		delete(d.flows, src)
		d.mu.Unlock()
	}()
	conn, err := r.dial(d.to)
	if err != nil {
		r.failed(d.to, err)
		r.pause(againAfter)
		return
	}
	count := r.carried[d.to.String()]
	ctx, end := context.WithCancel(r.ctx)
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	defer conn.Close()
	defer end()
	r.goes(func() {
		defer end()
		if err := r.back(ctx, d, src, conn, &count[1]); err != nil && ctx.Err() == nil {
			r.failed(d.to, err)
		}
	})
	for {
		select {
		case <-ctx.Done():
			r.pause(againAfter)
			return
		case p := <-q:
			// counted before it goes: its answer may be back, and the
			// relay closed, before Write has returned
			count[0].Add(int64(len(p)))
			if d.to.tcp {
				_ = conn.SetWriteDeadline(time.Now().Add(dialWait))
				if _, err := conn.Write(framed(p)); err != nil {
					count[0].Add(-int64(len(p)))
					r.failed(d.to, err)
					end()
				}
			} else if _, err := conn.Write(p); err != nil {
				count[0].Add(-int64(len(p))) // lost, as on any network; back says when it is over
			}
		}
	}
}

// back carries what the far side sends to src.
func (r *Relay) back(ctx context.Context, d *door, src netip.AddrPort, conn net.Conn, count *atomic.Int64) error {
	send := func(p []byte) {
		count.Add(int64(len(p))) // before it goes, as what goes out
		if _, err := d.conn.WriteToUDPAddrPort(p, src); err != nil {
			count.Add(-int64(len(p)))
		}
	}
	buf := make([]byte, 64<<10)
	if d.to.tcp {
		in := bufio.NewReaderSize(conn, 64<<10)
		for {
			if _, err := io.ReadFull(in, buf[:2]); err != nil {
				return err
			}
			p := buf[:binary.BigEndian.Uint16(buf)]
			if _, err := io.ReadFull(in, p); err != nil {
				return err
			}
			if len(p) > 0 {
				send(p)
			}
		}
	}
	for bad := 0; ; {
		n, err := conn.Read(buf)
		if err != nil {
			// "refused" is said once a packet; one that keeps failing is over
			if bad++; bad > 50 || ctx.Err() != nil {
				return err
			}
			if !r.pause(10 * time.Millisecond) {
				return err
			}
			continue
		}
		bad = 0
		send(buf[:n])
	}
}

func (r *Relay) dial(to far) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(r.ctx, dialWait)
	defer cancel()
	if to.tcp {
		if r.o.Dial != nil {
			return r.o.Dial(ctx, to.addr)
		}
		return netguard.Dial(nil)(ctx, "tcp", to.addr)
	}
	conn, err := netguard.Dial(nil)(ctx, "udp", to.addr)
	if u, ok := conn.(*net.UDPConn); ok {
		_ = u.SetReadBuffer(1 << 20)
		_ = u.SetWriteBuffer(1 << 20)
	}
	return conn, err
}

// framed is p as one goes over TCP (RFC 4571).
func framed(p []byte) []byte {
	b := make([]byte, 2+len(p))
	binary.BigEndian.PutUint16(b, uint16(len(p)))
	copy(b[2:], p)
	return b
}

func (r *Relay) failed(to far, err error) {
	r.mu.Lock()
	r.farError = to.String() + ": " + err.Error()
	r.mu.Unlock()
}

// pause waits d; false when the relay ended first.
func (r *Relay) pause(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-r.ctx.Done():
		return false
	}
}

// watch ends the relay once its client is gone or it may not go on.
func (r *Relay) watch() {
	for r.pause(cmp.Or(r.o.Look, 5*time.Second)) {
		if r.o.Live != nil && !r.o.Live() {
			r.end("it may no longer go on")
			return
		}
		if time.Since(r.start)-time.Duration(r.last.Load()) > idleAfter {
			r.end("the client is gone")
			return
		}
	}
}

// Close ends the relay, and returns once nothing of it is left.
func (r *Relay) Close() {
	r.end("closed")
	r.wg.Wait()
}

// goes starts do, which Close waits for. It ends the relay when it
// panics, and nothing else.
func (r *Relay) goes(do func()) {
	r.wg.Go(func() {
		if contain.Try("a relay", do) {
			contain.Try("a relay's end", func() { r.end("it broke") })
		}
	})
}

func (r *Relay) end(why string) {
	r.once.Do(func() {
		r.cancel()
		for _, d := range r.doors {
			d.conn.Close()
		}
		if r.o.Ended == nil {
			return
		}
		st := Stats{Why: why, For: time.Since(r.start)}
		most := int64(0)
		for to, n := range r.carried {
			out, in := n[0].Load(), n[1].Load()
			st.Out, st.In = st.Out+out, st.In+in
			// in alone says the way worked: a check that no one answers
			// goes out as well
			if in > most {
				most, st.Via = in, to
			}
		}
		r.mu.Lock()
		st.FarError = r.farError
		r.mu.Unlock()
		r.o.Ended(st)
	})
}
