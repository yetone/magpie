package androiddns

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Termux's resolv.conf names the servers: its nameserver lines, as
// host:port, and nothing else.
func TestServersReadsNameserverLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "resolv.conf")
	conf := "# Termux's\nnameserver 8.8.8.8\n" +
		"nameserver ::1\n" +
		"search example.com\n" +
		"options edns0\n" +
		"nameserver not-an-address\n" +
		"nameserver\n" +
		"nameserver 1.1.1.1  # trailing comment\n" +
		"nameserver 9.9.9.9\n"
	if err := os.WriteFile(p, []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []string{"8.8.8.8:53", "[::1]:53", "1.1.1.1:53"}
	if got := Servers(p); !slices.Equal(got, want) {
		t.Fatalf("servers %q, want %q", got, want)
	}
}

// A file that names no server is no resolv.conf, and neither is one that
// isn't there: the next path is read, and none left is no servers.
func TestServersSkipsWhatNamesNone(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, []byte("# nothing here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(dir, "good")
	if err := os.WriteFile(good, []byte("nameserver 10.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")
	if got := Servers(missing, empty, good); !slices.Equal(got, []string{"10.0.0.1:53"}) {
		t.Fatalf("servers %q, want the good file's", got)
	}
	if got := Servers(missing, empty); got != nil {
		t.Fatalf("servers %q, want none", got)
	}
}

// Go's own resolv.conf decides: when it names a server, Go asks that one
// and nothing is moved, and off Android nothing is moved either.
func TestDialForLeavesAResolvConfAlone(t *testing.T) {
	dir := t.TempDir()
	etc := filepath.Join(dir, "etc")
	termux := filepath.Join(dir, "termux")
	os.WriteFile(etc, []byte("nameserver 192.168.1.1\n"), 0o644)
	os.WriteFile(termux, []byte("nameserver 8.8.8.8\n"), 0o644)
	missing := filepath.Join(dir, "missing")
	if dialFor(etc, true, termux) != nil {
		t.Fatal("moved though Go's resolv.conf names a server")
	}
	if dialFor(missing, false, termux) != nil {
		t.Fatal("moved off Android")
	}
	if dialFor(missing, true, termux) == nil {
		t.Fatal("left alone on Android with no resolv.conf")
	}
	// no Termux: netd still answers, as it does any Android process's
	if dialFor(missing, true, "") == nil {
		t.Fatal("left alone outside Termux")
	}
}

// Only the addresses Go made up are moved: the first to netd, the second
// to the first server Termux names, and an address Go read from a
// resolv.conf goes where Go sent it.
func TestUpstreamForMovesOnlyTheFallbacks(t *testing.T) {
	servers := []string{"10.0.0.1:53", "10.0.0.2:53"}
	for _, c := range []struct {
		netd    string
		servers []string
		address string
		want    string
	}{
		{"/netd", servers, "127.0.0.1:53", "/netd"},
		{"/netd", servers, "[::1]:53", "10.0.0.1:53"},
		{"/netd", nil, "[::1]:53", "/netd"},
		{"", servers, "127.0.0.1:53", "10.0.0.1:53"},
		{"", servers, "[::1]:53", "10.0.0.2:53"},
		{"", servers[:1], "[::1]:53", "10.0.0.1:53"},
		{"/netd", servers, "192.168.1.1:53", ""},
		{"/netd", servers, "8.8.8.8:53", ""},
		{"", nil, "127.0.0.1:53", ""},
	} {
		if got := upstreamFor(c.netd, c.servers, c.address); got != c.want {
			t.Errorf("upstreamFor(%q, %q, %q) = %q, want %q", c.netd, c.servers, c.address, got, c.want)
		}
	}
}

// fakeNetd is netd's dnsproxyd socket, answering getaddrinfo as AOSP's
// DnsProxyListener does: "222\0" and the addrinfo entries big-endian, the
// sockaddr in the device's own (little-endian) order, or "401\0", a
// length and the EAI code.
type fakeNetd struct {
	path  string
	addrs map[string][]netip.Addr // name → its addresses
	eai   map[string]int32        // name → the getaddrinfo error netd gives
	mu    sync.Mutex
	asked []string // "name family"
}

func startNetd(t *testing.T) *fakeNetd {
	t.Helper()
	// a unix socket's path is short on macOS (104 bytes); t.TempDir's can
	// pass that
	dir, err := os.MkdirTemp("", "nd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := &fakeNetd{path: filepath.Join(dir, "dnsproxyd"), addrs: map[string][]netip.Addr{}, eai: map[string]int32{}}
	ln, err := net.Listen("unix", f.path)
	if err != nil {
		t.Skipf("no unix sockets here: %v", err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.Close()
				f.serve(c)
			}()
		}
	}()
	return f
}

func (f *fakeNetd) serve(c net.Conn) {
	c.SetDeadline(time.Now().Add(30 * time.Second))
	cmd, err := bufio.NewReader(c).ReadString(0)
	if err != nil {
		return
	}
	argv := strings.Fields(strings.TrimSuffix(cmd, "\x00"))
	if len(argv) != 8 || argv[0] != "getaddrinfo" {
		c.Write([]byte("500\x00"))
		return
	}
	name := argv[1]
	family, _ := strconv.Atoi(argv[4])
	f.mu.Lock()
	f.asked = append(f.asked, name+" "+argv[4])
	f.mu.Unlock()
	be := func(b []byte, v int32) []byte { return binary.BigEndian.AppendUint32(b, uint32(v)) }
	var out []byte
	var addrs []netip.Addr
	for _, a := range f.addrs[name] {
		if (family == afInet) == a.Is4() {
			addrs = append(addrs, a)
		}
	}
	eai, failed := f.eai[name]
	if !failed && len(addrs) == 0 {
		eai, failed = eaiNoData, true
	}
	if failed {
		out = append([]byte("401\x00"), be(nil, 4)...)
		out = binary.LittleEndian.AppendUint32(out, uint32(eai))
		c.Write(out)
		return
	}
	out = []byte("222\x00")
	for i, a := range addrs {
		out = be(out, 1)
		out = be(out, 0)             // ai_flags
		out = be(out, int32(family)) // ai_family
		out = be(out, sockStream)    // ai_socktype
		out = be(out, 6)             // ai_protocol
		sa := binary.LittleEndian.AppendUint16(nil, uint16(family))
		sa = append(sa, 0, 0) // port
		if a.Is4() {
			b := a.As4()
			sa = append(append(sa, b[:]...), make([]byte, 8)...)
		} else {
			b := a.As16()
			sa = append(append(append(sa, 0, 0, 0, 0), b[:]...), 0, 0, 0, 0)
		}
		out = be(out, int32(len(sa)))
		out = append(out, sa...)
		if i == 0 {
			canon := name + "\x00"
			out = be(out, int32(len(canon)))
			out = append(out, canon...)
		} else {
			out = be(out, 0)
		}
	}
	c.Write(be(out, 0))
}

func (f *fakeNetd) wasAsked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

// droppedServer is a name server a network drops plain DNS to: its
// queries arrive and nothing comes back (Baidaofu's 8.8.8.8 on #2872).
func droppedServer(t *testing.T) string {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			if _, _, err := pc.ReadFrom(buf); err != nil {
				return
			}
		}
	}()
	return pc.LocalAddr().String()
}

// asGoOnAndroid is a resolver whose every query goes where Go's sends it
// on Android, with no resolv.conf: to its first fallback, 127.0.0.1:53.
// The test machine's own resolv.conf picks the servers Go asks, so the
// test stands in for Android by moving each to that address before the
// Dial under test sees it.
func asGoOnAndroid(dial func(ctx context.Context, network, address string) (net.Conn, error)) *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return dial(ctx, network, fallbacks[0])
	}}
}

// On Android, Go's resolver asks 127.0.0.1:53, where nothing listens.
// Through Dial, that query is answered by netd, as every app's lookup is,
// even where the public server Termux's resolv.conf names is dropped
// (#2872: Baidaofu's phone behind a VPN). Both of the name's families come
// back, and netd was asked for each.
func TestNetdAnswersGoOnAndroid(t *testing.T) {
	netd := startNetd(t)
	netd.addrs["usemagpie.example"] = []netip.Addr{
		netip.MustParseAddr("104.21.91.163"),
		netip.MustParseAddr("172.67.175.136"),
		netip.MustParseAddr("2606:4700:3030::6815:5ba3"),
	}
	r := asGoOnAndroid(Dial(netd.path, []string{droppedServer(t)}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	got, err := r.LookupHost(ctx, "usemagpie.example")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	slices.Sort(got)
	want := []string{"104.21.91.163", "172.67.175.136", "2606:4700:3030::6815:5ba3"}
	if !slices.Equal(got, want) {
		t.Fatalf("lookup gave %q, want %q", got, want)
	}
	asked := netd.wasAsked()
	slices.Sort(asked)
	if !slices.Equal(asked, []string{"usemagpie.example 10", "usemagpie.example 2"}) {
		t.Fatalf("netd was asked %q, want each family of usemagpie.example once", asked)
	}
}

// A name netd has no address for is "no such host" from netd itself: Go
// isn't sent on to a server netd's network may drop, to wait out its
// timeout.
func TestNetdsNoSuchHostEndsTheLookup(t *testing.T) {
	netd := startNetd(t)
	r := asGoOnAndroid(Dial(netd.path, []string{droppedServer(t)}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := r.LookupHost(ctx, "nowhere.example")
	var dnsErr *net.DNSError
	if !errors.As(err, &dnsErr) || !dnsErr.IsNotFound {
		t.Fatalf("lookup: %v, want no such host", err)
	}
	if dnsErr.IsTimeout {
		t.Fatalf("lookup timed out: %v", err)
	}
}

// When netd fails, the query Go aimed at its second fallback reaches the
// server Termux's resolv.conf names, so a Termux whose netd can't be asked
// resolves as x500x's patch made it.
func TestNetdFailingSendsGoToTermuxsServer(t *testing.T) {
	netd := startNetd(t)
	netd.eai["usemagpie.example"] = 2 // EAI_AGAIN
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 1500)
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		a, err := answer(buf[:n], func(string, int) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("203.0.113.9")}, nil
		})
		if err == nil {
			pc.WriteTo(a, from)
		}
	}()
	dial := Dial(netd.path, []string{pc.LocalAddr().String()})
	q := query(t, "usemagpie.example", dnsmessage.TypeA)

	if h, _ := exchange(t, dial, "127.0.0.1:53", q); h.RCode != dnsmessage.RCodeServerFailure {
		t.Fatalf("netd's failure answered %v, want SERVFAIL so Go tries its next server", h.RCode)
	}
	h, addrs := exchange(t, dial, "[::1]:53", q)
	if h.RCode != dnsmessage.RCodeSuccess || !slices.Equal(addrs, []string{"203.0.113.9"}) {
		t.Fatalf("Termux's server answered %v %q, want 203.0.113.9", h.RCode, addrs)
	}
}

// A socket that isn't there fails the dial, with what Go puts in its
// error, and Go goes on to its next server.
func TestNoNetdIsTheDialsError(t *testing.T) {
	dial := Dial(filepath.Join(t.TempDir(), "none"), nil)
	if c, err := dial(context.Background(), "udp", "127.0.0.1:53"); err == nil {
		c.Close()
		t.Fatal("dialled a netd that isn't there")
	}
}

func query(t *testing.T, name string, typ dnsmessage.Type) []byte {
	t.Helper()
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 7, RecursionDesired: true})
	b.StartQuestions()
	b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(name + "."), Type: typ, Class: dnsmessage.ClassINET})
	q, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// exchange sends q as Go's resolver does to what dial gives for address:
// as a datagram to a PacketConn, length-prefixed to a stream.
func exchange(t *testing.T, dial func(ctx context.Context, network, address string) (net.Conn, error), address string, q []byte) (dnsmessage.Header, []string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := dial(ctx, "udp", address)
	if err != nil {
		t.Fatalf("dial %s: %v", address, err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(30 * time.Second))
	buf := make([]byte, 1500)
	var n int
	if _, ok := c.(net.PacketConn); ok {
		if _, err := c.Write(q); err != nil {
			t.Fatal(err)
		}
		if n, err = c.Read(buf); err != nil {
			t.Fatalf("read from %s: %v", address, err)
		}
	} else {
		if _, err := c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(q))), q...)); err != nil {
			t.Fatal(err)
		}
		var l [2]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			t.Fatalf("read from %s: %v", address, err)
		}
		n = int(binary.BigEndian.Uint16(l[:]))
		if _, err := io.ReadFull(c, buf[:n]); err != nil {
			t.Fatal(err)
		}
	}
	var p dnsmessage.Parser
	h, err := p.Start(buf[:n])
	if err != nil {
		t.Fatal(err)
	}
	p.SkipAllQuestions()
	var addrs []string
	for {
		rh, err := p.AnswerHeader()
		if err != nil {
			break
		}
		if rh.Type == dnsmessage.TypeA {
			a, _ := p.AResource()
			addrs = append(addrs, netip.AddrFrom4(a.A).String())
		} else {
			p.SkipAnswer()
		}
	}
	return h, addrs
}
