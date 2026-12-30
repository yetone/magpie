package relay

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var here = netip.MustParseAddr("127.0.0.1")

func options() Options {
	return Options{Look: 10 * time.Millisecond, At: []netip.Addr{here}, From: func(at, src netip.Addr) bool { return src == at }}
}

// quick has a relay give up a client after idle, and try a way out that
// failed again soon, for the test's length.
func quick(t *testing.T, idle time.Duration) {
	t.Helper()
	i, a := idleAfter, againAfter
	idleAfter, againAfter = idle, 10*time.Millisecond
	t.Cleanup(func() { idleAfter, againAfter = i, a })
}

// udpFar is a far side that answers each packet with "far " before it.
func udpFar(t *testing.T) string {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		b := make([]byte, 2000)
		for {
			n, src, err := c.ReadFromUDP(b)
			if err != nil {
				return
			}
			_, _ = c.WriteToUDP(append([]byte("far "), b[:n]...), src)
		}
	}()
	return c.LocalAddr().String()
}

// tcpFar is the same over TCP, each packet framed. It counts its
// connections, and ends one that says "bye".
func tcpFar(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var n atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			go func() {
				defer c.Close()
				in := bufio.NewReader(c)
				for {
					var l [2]byte
					if _, err := io.ReadFull(in, l[:]); err != nil {
						return
					}
					p := make([]byte, binary.BigEndian.Uint16(l[:]))
					if _, err := io.ReadFull(in, p); err != nil || string(p) == "bye" {
						return
					}
					_, _ = c.Write(framed(append([]byte("far "), p...)))
				}
			}()
		}
	}()
	return ln.Addr().String(), &n
}

func line(proto, addr string, priority int, more string) string {
	h, p, _ := net.SplitHostPort(addr)
	return fmt.Sprintf("a=candidate:1 1 %s %d %s %s typ host%s\r\n", proto, priority, h, p, more)
}

const head, tail = "v=0\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=ice-ufrag:u\r\n", "a=end-of-candidates\r\na=fingerprint:sha-256 AA\r\n"

func open(t *testing.T, candidates string, o Options) (string, *Relay) {
	t.Helper()
	sdp, r, err := Open(head+candidates+tail, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return sdp, r
}

// doorsOf are the addresses an answer names.
func doorsOf(t *testing.T, sdp string) (out []string) {
	t.Helper()
	for l := range strings.Lines(sdp) {
		if c, ok := readCandidate(strings.TrimRight(l, "\r\n")); ok {
			out = append(out, c.addr)
		}
	}
	return out
}

// client is a socket of the client's, and says hears what came back to one
// packet, "" for nothing in the time given.
type client struct{ *net.UDPConn }

func dial(t *testing.T, to string) client {
	t.Helper()
	c, err := net.Dial("udp", to)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return client{c.(*net.UDPConn)}
}

func (c client) says(p string, wait time.Duration) string {
	if _, err := c.Write([]byte(p)); err != nil {
		return ""
	}
	b := make([]byte, 65536)
	_ = c.SetReadDeadline(time.Now().Add(wait))
	n, err := c.Read(b)
	if err != nil {
		return ""
	}
	return string(b[:n])
}

// hears says p until it is answered: a way out is still opening at first.
func (c client) hears(t *testing.T, p string) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); {
		if c.says(p, 500*time.Millisecond) == "far "+p {
			return
		}
	}
	t.Fatalf("%q was never answered", p)
}

// The answer comes back as it was, but for the addresses: each is one of
// this computer's, of its own for every address of the far side's.
func TestAnswer(t *testing.T) {
	a, b := udpFar(t), udpFar(t)
	over, _ := tcpFar(t)
	sdp, _ := open(t, line("udp", a, 2000, "")+line("UDP", b, 1000, " generation 0")+line("tcp", over, 500, " tcptype passive")+
		line("tcp", a, 400, " tcptype active")+line("udp", "192.0.2.1:0", 5, ""), options())
	if !strings.HasPrefix(sdp, head) || !strings.HasSuffix(sdp, tail) || strings.Count(sdp, "\n") != strings.Count(sdp, "\r\n") {
		t.Errorf("the rest of the answer changed: %q", sdp)
	}
	got := doorsOf(t, sdp)
	if len(got) != 3 || strings.Contains(sdp, " "+a[strings.LastIndex(a, ":")+1:]+" ") || strings.Contains(sdp, "192.0.2.1") {
		t.Fatalf("the answer names %v: %q", got, sdp)
	}
	for i, want := range []string{" udp 2000 127.0.0.1 ", " udp 1000 127.0.0.1 ", " udp 500 127.0.0.1 "} {
		if !strings.Contains(sdp, want) {
			t.Errorf("address %d lacks %q: %q", i, want, sdp)
		}
	}
	for i, d := range got {
		c := dial(t, d)
		c.hears(t, fmt.Sprintf("hello %d", i))
	}
}

// Media that share one connection name the same addresses, and share the
// relay's too.
func TestAnswerNamesAnAddressTwice(t *testing.T) {
	a := udpFar(t)
	sdp, r := open(t, line("udp", a, 9, "")+"m=audio 9 UDP/TLS/RTP/SAVPF 111\r\n"+line("udp", a, 9, ""), options())
	if got := doorsOf(t, sdp); len(got) != 2 || got[0] != got[1] || len(r.doors) != 1 {
		t.Errorf("named %v over %d sockets", got, len(r.doors))
	}
}

func TestAnswerWithoutAnAddress(t *testing.T) {
	for _, c := range []string{"", line("tcp", "127.0.0.1:9", 1, " tcptype active"), "a=candidate:1 1 udp x 127.0.0.1 9 typ host\r\n", "a=candidate:1 1\r\n"} {
		if sdp, r, err := Open(head+c+tail, options()); !errors.Is(err, ErrNoAddress) || r != nil || sdp != "" {
			t.Errorf("%q: %q %v %v", c, sdp, r, err)
		}
	}
	if _, _, err := Open(head+line("udp", "127.0.0.1:9", 1, "")+tail, Options{At: []netip.Addr{netip.MustParseAddr("192.0.2.1")}, From: options().From}); err == nil || errors.Is(err, ErrNoAddress) {
		t.Errorf("an address that isn't this computer's: %v", err)
	}
}

// Kept, the far side's own addresses come after the relay's.
func TestAnswerKeeps(t *testing.T) {
	o := options()
	o.Keep = true
	a := udpFar(t)
	sdp, _ := open(t, line("udp", a, 2000, " generation 0"), o)
	got := doorsOf(t, sdp)
	if len(got) != 2 || got[0] == a || got[1] != a || !strings.Contains(sdp, " udp 1000 ") || !strings.Contains(sdp, " typ host generation 0\r\n") {
		t.Errorf("kept as %q", sdp)
	}
}

// Each packet goes to the far side whole and what it answers comes back to
// the socket it came from, over UDP and over TCP.
func TestCarries(t *testing.T) {
	tcp, _ := tcpFar(t)
	for proto, c := range map[string]string{"udp": line("udp", udpFar(t), 9, ""), "tcp": line("tcp", tcp, 9, " tcptype passive")} {
		t.Run(proto, func(t *testing.T) {
			ended := make(chan Stats, 1)
			o := options()
			o.Ended = func(s Stats) { ended <- s }
			sdp, r := open(t, c, o)
			to := doorsOf(t, sdp)[0]
			one, two := dial(t, to), dial(t, to)
			one.hears(t, "one")
			two.hears(t, "two")
			big := strings.Repeat("x", 1400)
			one.hears(t, big)
			r.Close()
			s := <-ended
			if s.Why != "closed" || !strings.HasPrefix(s.Via, proto+" 127.0.0.1:") || s.Out < 1406 || s.In < s.Out {
				t.Errorf("carried %+v", s)
			}
			if got := one.says("three", 100*time.Millisecond); got != "" {
				t.Errorf("a closed relay answered %q", got)
			}
		})
	}
}

// lateConn is a connection whose Write returns only once it is closed,
// long after what it wrote has arrived.
type lateConn struct {
	net.Conn
	closed context.Context
	end    context.CancelFunc
}

func (c lateConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	<-c.closed.Done()
	return n, err
}

func (c lateConn) Close() error {
	c.end()
	return c.Conn.Close()
}

// A packet that was answered is counted, also when the relay is closed
// before its Write has returned.
func TestCountsWhatWasAnswered(t *testing.T) {
	addr, _ := tcpFar(t)
	ended := make(chan Stats, 1)
	o := options()
	o.Ended = func(s Stats) { ended <- s }
	o.Dial = func(ctx context.Context, addr string) (net.Conn, error) {
		c, err := new(net.Dialer).DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, err
		}
		closed, end := context.WithCancel(context.Background())
		return lateConn{c, closed, end}, nil
	}
	sdp, r := open(t, line("tcp", addr, 9, " tcptype passive"), o)
	dial(t, doorsOf(t, sdp)[0]).hears(t, "one")
	r.Close()
	if s := <-ended; s.Out != 3 || s.In < 7 {
		t.Errorf("carried %+v", s)
	}
}

// What another computer, or another address of this one, sends to a door
// is dropped, and opens no way out.
func TestFrom(t *testing.T) {
	addr, conns := tcpFar(t)
	o := options()
	var asked atomic.Int32
	let := atomic.Bool{}
	o.From = func(at, src netip.Addr) bool {
		if at != here || src != here {
			t.Errorf("asked about %s at %s", src, at)
		}
		asked.Add(1)
		return let.Load()
	}
	sdp, _ := open(t, line("tcp", addr, 9, " tcptype passive"), o)
	c := dial(t, doorsOf(t, sdp)[0])
	for end := time.Now().Add(15 * time.Second); asked.Load() < 3; {
		if c.says("hello", 20*time.Millisecond); time.Now().After(end) {
			t.Fatal("packets were taken without asking who they are from")
		}
	}
	if n := conns.Load(); n != 0 {
		t.Errorf("%d connections for a stranger", n)
	}
	let.Store(true)
	c.hears(t, "hello")
}

// NoUDP goes out over TCP by the Dial given, and over UDP only for a far
// side that takes nothing else.
func TestNoUDP(t *testing.T) {
	tcp, _ := tcpFar(t)
	var dialled atomic.Int32
	o := options()
	o.NoUDP = true
	o.Dial = func(ctx context.Context, addr string) (net.Conn, error) {
		if addr != "198.51.100.7:443" {
			t.Errorf("dialled %s", addr)
		}
		dialled.Add(1)
		return (&net.Dialer{}).DialContext(ctx, "tcp", tcp)
	}
	sdp, r := open(t, line("udp", udpFar(t), 9, "")+line("tcp", "198.51.100.7:443", 8, " tcptype passive"), o)
	if len(doorsOf(t, sdp)) != 1 || !r.doors[0].to.tcp {
		t.Fatalf("named %q", sdp)
	}
	dial(t, doorsOf(t, sdp)[0]).hears(t, "hello")
	if dialled.Load() != 1 {
		t.Errorf("dialled %d times", dialled.Load())
	}
	sdp, _ = open(t, line("udp", udpFar(t), 9, ""), o)
	dial(t, doorsOf(t, sdp)[0]).hears(t, "hello")
}

// A connection the far side ended is opened again for the next packet, and
// one that can't be opened is tried again.
func TestOpensAgain(t *testing.T) {
	quick(t, time.Minute)
	addr, conns := tcpFar(t)
	o := options()
	var fails atomic.Int32
	fails.Store(2)
	o.Dial = func(ctx context.Context, addr string) (net.Conn, error) {
		if fails.Add(-1) >= 0 {
			return nil, errors.New("no way")
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	sdp, _ := open(t, line("tcp", addr, 9, " tcptype passive"), o)
	c := dial(t, doorsOf(t, sdp)[0])
	c.hears(t, "one")
	c.says("bye", 50*time.Millisecond)
	c.hears(t, "two")
	if n := conns.Load(); n < 2 {
		t.Errorf("%d connections", n)
	}
}

// A relay whose client is gone ends by itself, and one whose client is
// there doesn't, however long it lasts.
func TestEndsWithItsClient(t *testing.T) {
	quick(t, 2*time.Second)
	ended := make(chan Stats, 1)
	o := options()
	o.Ended = func(s Stats) { ended <- s }
	sdp, _ := open(t, line("udp", udpFar(t), 9, ""), o)
	c := dial(t, doorsOf(t, sdp)[0])
	for start := time.Now(); time.Since(start) < 4*time.Second; time.Sleep(50 * time.Millisecond) {
		c.hears(t, "still here")
	}
	select {
	case s := <-ended:
		t.Fatalf("ended with its client there: %+v", s)
	default:
	}
	select {
	case s := <-ended:
		if s.Why != "the client is gone" {
			t.Errorf("ended: %+v", s)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("never ended")
	}
}

func TestEndsWhenItMayNotGoOn(t *testing.T) {
	quick(t, time.Minute)
	ended := make(chan Stats, 1)
	var live atomic.Bool
	live.Store(true)
	o := options()
	o.Live, o.Ended = live.Load, func(s Stats) { ended <- s }
	sdp, _ := open(t, line("udp", udpFar(t), 9, ""), o)
	c := dial(t, doorsOf(t, sdp)[0])
	c.hears(t, "hello")
	live.Store(false)
	select {
	case s := <-ended:
		if s.Why != "it may no longer go on" {
			t.Errorf("ended: %+v", s)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("never ended")
	}
	if got := c.says("hello", 100*time.Millisecond); got != "" {
		t.Errorf("answered %q after its end", got)
	}
}
