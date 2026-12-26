package gateway

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	skyrelay "github.com/yetone/magpie/internal/skydive/relay"
)

// skydiveMedia stands in for OpenAI's media server, over UDP and TCP: it
// answers each packet with "far " before it, and says is the 201 whose
// answer names both its addresses.
type skydiveMedia struct {
	udp, tcp, says string
	byUDP          atomic.Int32 // packets it had over UDP
}

func skydiveFar(t *testing.T) *skydiveMedia {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(); ln.Close() })
	m := &skydiveMedia{udp: c.LocalAddr().String(), tcp: ln.Addr().String()}
	go func() {
		b := make([]byte, 2000)
		for {
			n, src, err := c.ReadFromUDP(b)
			if err != nil {
				return
			}
			m.byUDP.Add(1)
			_, _ = c.WriteToUDP(append([]byte("far "), b[:n]...), src)
		}
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var size [2]byte
				for {
					if _, err := io.ReadFull(c, size[:]); err != nil {
						return
					}
					b := make([]byte, binary.BigEndian.Uint16(size[:]))
					if _, err := io.ReadFull(c, b); err != nil {
						return
					}
					b = append([]byte("far "), b...)
					_, _ = c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...))
				}
			}()
		}
	}()
	sdp, _ := json.Marshal(fmt.Sprintf("v=0\r\na=ice-ufrag:u\r\na=candidate:1 1 udp 2000 127.0.0.1 %d typ host\r\na=candidate:2 1 tcp 1000 127.0.0.1 %d typ host tcptype passive\r\na=fingerprint:sha-256 AA\r\n",
		c.LocalAddr().(*net.UDPAddr).Port, ln.Addr().(*net.TCPAddr).Port))
	m.says = `{"session":{"id":"sess_1","expires_at":12345678901234567890},"transport":{"type":"webrtc","sdp":` + string(sdp) + `},"more":[1.50]}`
	return m
}

// skydiveCandidates are the candidates ("udp host:port" / "tcp host:port")
// the answer in body names. Including the transport avoids mistaking a
// relay's UDP door for OpenAI's TCP listener when both get the same port
// number (#11424).
func skydiveCandidates(t *testing.T, body []byte) (out []string) {
	t.Helper()
	var v struct{ Transport struct{ SDP string } }
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	for line := range strings.Lines(v.Transport.SDP) {
		if f := strings.Fields(line); strings.HasPrefix(line, "a=candidate:") {
			out = append(out, strings.ToLower(f[2])+" "+net.JoinHostPort(f[4], f[5]))
		}
	}
	return out
}

// skydiveNames are the addresses the answer in body names.
func skydiveNames(t *testing.T, body []byte) (out []string) {
	t.Helper()
	for _, c := range skydiveCandidates(t, body) {
		_, addr, _ := strings.Cut(c, " ")
		out = append(out, addr)
	}
	return out
}

// A relay's UDP door can legally receive the same port number as OpenAI's
// TCP listener; skydiveCandidates keeps the transport so the two stay apart
// while still catching a leaked OpenAI candidate (#11424).
func TestSkydiveCandidatesKeepProtocol(t *testing.T) {
	body := []byte(`{"transport":{"sdp":"v=0\r\na=candidate:1 1 udp 2000 127.0.0.1 53079 typ host\r\na=candidate:2 1 udp 1000 127.0.0.1 50272 typ host\r\n"}}`)
	got := skydiveCandidates(t, body)
	if slices.Contains(got, "tcp 127.0.0.1:50272") || !slices.Contains(got, "udp 127.0.0.1:50272") {
		t.Fatalf("UDP door collided with TCP listener: %v", got)
	}
	leaked := []byte(`{"transport":{"sdp":"v=0\r\na=candidate:1 1 tcp 1000 127.0.0.1 50272 typ host tcptype passive\r\n"}}`)
	if !slices.Contains(skydiveCandidates(t, leaked), "tcp 127.0.0.1:50272") {
		t.Fatalf("leaked TCP candidate missed")
	}
}

// skydiveReaches says whether a packet sent to addr is answered by the far
// side within wait.
func skydiveReaches(t *testing.T, addr string, wait time.Duration) bool {
	t.Helper()
	c, err := net.Dial("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	b := make([]byte, 100)
	for end := time.Now().Add(wait); time.Now().Before(end); {
		_, _ = c.Write([]byte("hello"))
		_ = c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		if n, err := c.Read(b); err == nil {
			return string(b[:n]) == "far hello"
		}
	}
	return false
}

// skydiveEnds waits until s carries n sessions.
func skydiveEnds(t *testing.T, s *Server, n int) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		s.skydives.mu.Lock()
		on := len(s.skydives.on)
		s.skydives.mu.Unlock()
		if on == n {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("carries %d sessions, want %d", on, n)
		}
	}
}

// skydiveCarrier is a gateway with Skydive on; open starts a session, for a
// key's secret or "", and gives the first address its client is told.
func skydiveCarrier(t *testing.T) (s *Server, open func(secret string) string) {
	t.Helper()
	codexSignedIn(t)
	far := skydiveFar(t)
	skydiveUp(t, func(string) (int, string) { return http.StatusCreated, far.says })
	skydiveOn(t)
	was := skydiveLook
	skydiveLook = 10 * time.Millisecond
	s = New()
	t.Cleanup(func() { s.skydives.end(); skydiveLook = was })
	return s, func(secret string) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/realtime/sd", strings.NewReader(skydiveAsk))
		r.RemoteAddr = "127.0.0.1:50123"
		if secret != "" {
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusCreated {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		cands := skydiveCandidates(t, w.Body.Bytes())
		if len(cands) == 0 || !strings.HasPrefix(cands[0], "udp 127.0.0.1:") || slices.Contains(cands, "udp "+far.udp) || slices.Contains(cands, "tcp "+far.tcp) {
			t.Fatalf("the client is told %v, and OpenAI is at udp %s and tcp %s", cands, far.udp, far.tcp)
		}
		for _, more := range []string{`"id":"sess_1"`, `"expires_at":12345678901234567890`, `"more":[1.50]`, `a=ice-ufrag:u\r\n`, `a=fingerprint:sha-256 AA\r\n`} {
			if !strings.Contains(w.Body.String(), more) {
				t.Errorf("the answer lost %s: %s", more, w.Body)
			}
		}
		return strings.TrimPrefix(cands[0], "udp ")
	}
}

// A session goes through the gateway: its client is told the gateway's
// address alone, what it sends there reaches OpenAI, and what OpenAI sends
// comes back. Turning Skydive off, or the key it was opened with, ends it,
// as the gateway's own end does.
func TestSkydiveCarried(t *testing.T) {
	s, open := skydiveCarrier(t)
	secret, err := access.Update("add-key", access.Change{Name: "one"})
	if err != nil {
		t.Fatal(err)
	}
	keys, err := access.List()
	if err != nil || len(keys) != 1 {
		t.Fatal(keys, err)
	}
	mine, keyed := open(""), open(secret)
	for _, at := range []string{mine, keyed} {
		if !skydiveReaches(t, at, 20*time.Second) {
			t.Fatalf("nothing came back through %s", at)
		}
	}
	skydiveEnds(t, s, 2)
	if _, err := access.Update("remove-key", access.Change{Key: keys[0].ID}); err != nil {
		t.Fatal(err)
	}
	skydiveEnds(t, s, 1)
	if skydiveReaches(t, keyed, 300*time.Millisecond) {
		t.Error("a session goes on after its key is gone")
	}
	if !skydiveReaches(t, mine, 20*time.Second) {
		t.Error("another's key ended the user's own session")
	}
	if err := settings.SetSkydive(false); err != nil {
		t.Fatal(err)
	}
	skydiveEnds(t, s, 0)
	if skydiveReaches(t, mine, 300*time.Millisecond) {
		t.Error("a session goes on with Skydive off")
	}

	skydiveOn(t)
	last := open("")
	s.skydives.end()
	skydiveEnds(t, s, 0)
	if skydiveReaches(t, last, 300*time.Millisecond) {
		t.Error("a session goes on after the gateway's end")
	}
	r := httptest.NewRequest("POST", "/realtime/sd", strings.NewReader(skydiveAsk))
	r.RemoteAddr = "127.0.0.1:50123"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "candidate") {
		t.Errorf("a session opened as the gateway ends: %d %s", w.Code, w.Body)
	}
}

// A session opened at the gateway's own port is over once the gateway has
// stopped.
func TestSkydiveEndsWithTheGateway(t *testing.T) {
	s, _ := skydiveCarrier(t)
	skydiveLook = time.Hour // its own look must not be what ends it
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	stop, done := listening(t, s)
	defer stop()
	s.lnMu.Lock()
	at := s.ln.Addr().String()
	s.lnMu.Unlock()
	c := http.Client{Transport: &http.Transport{}, Timeout: 30 * time.Second}
	res, err := c.Post("http://"+at+"/realtime/sd", "application/json", strings.NewReader(skydiveAsk))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	c.CloseIdleConnections()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
	door := skydiveNames(t, body)[0]
	if !skydiveReaches(t, door, 20*time.Second) {
		t.Fatalf("nothing came back through %s", door)
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	skydiveEnds(t, s, 0)
	if skydiveReaches(t, door, 300*time.Millisecond) {
		t.Error("a session goes on after the gateway stopped")
	}
}

// Who a session is carried for, and where: a client on this computer at
// its own addresses alone, one elsewhere at the address it called, with
// OpenAI's own left as the second way. One a tunnel stands before can't
// send the gateway a packet, and keeps ChatGPT's answer.
func TestSkydiveDoors(t *testing.T) {
	codexSignedIn(t)
	heldOwnAddrs(t, func() ([]net.Addr, error) {
		var out []net.Addr
		for _, a := range []string{"127.0.0.1/8", "::1/128", "192.168.1.7/24", "169.254.3.4/16", "fd00::7/64"} {
			ip, n, _ := net.ParseCIDR(a)
			out = append(out, &net.IPNet{IP: ip, Mask: n.Mask})
		}
		return out, nil
	})
	at := func(remote, local string, h ...string) *http.Request {
		r := httptest.NewRequest("POST", "/realtime/sd", nil)
		r.RemoteAddr = remote
		if len(h) > 0 {
			r.Header.Set(h[0], h[1])
		}
		if local != "" {
			r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(net.TCPAddrFromAddrPort(netip.MustParseAddrPort(local)))))
		}
		return r
	}
	for name, c := range map[string]struct {
		r           *http.Request
		at          string // "" for not carried
		keep        bool
		takes, cuts string // src at the last address given
	}{
		"here":                  {at("127.0.0.1:5000", "127.0.0.1:3425"), "127.0.0.1 192.168.1.7", false, "192.168.1.7", "192.168.1.8"},
		"here, by its own name": {at("192.168.1.7:5000", "192.168.1.7:3425"), "127.0.0.1 192.168.1.7", false, "192.168.1.7", "127.0.0.1"},
		"elsewhere":             {at("192.168.1.9:5000", "192.168.1.7:3425"), "192.168.1.7", true, "192.168.1.9", "192.168.1.7"},
		"elsewhere, on IPv6":    {at("[fd00::9]:5000", "[fd00::7]:3425"), "fd00::7", true, "fd00::9", "fd00::8"},
		"elsewhere, v4 in v6":   {at("[::ffff:192.168.1.9]:5000", "[::ffff:192.168.1.7]:3425"), "192.168.1.7", true, "192.168.1.9", "192.168.1.8"},
		"a tunnel":              {at("127.0.0.1:5000", "127.0.0.1:3425", "X-Forwarded-For", "203.0.113.5"), "", false, "", ""},
		"a proxy elsewhere":     {at("192.168.1.9:5000", "192.168.1.7:3425", "Via", "1.1 x"), "", false, "", ""},
		"the page's port":       {at("127.0.0.1:5000", "127.0.0.1:3425", PagePortHeader, "1"), "", false, "", ""},
		"no address known":      {at("192.168.1.9:5000", ""), "", false, "", ""},
	} {
		o, ok := skydiveDoors(c.r)
		var got []string
		for _, a := range o.At {
			got = append(got, a.String())
		}
		if ok != (c.at != "") || strings.Join(got, " ") != c.at || o.Keep != c.keep {
			t.Errorf("%s: at %v, keep %v, %v", name, got, o.Keep, ok)
			continue
		}
		if ok {
			last := o.At[len(o.At)-1]
			if !o.From(last, netip.MustParseAddr(c.takes)) || o.From(last, netip.MustParseAddr(c.cuts)) {
				t.Errorf("%s: at %s it takes %s: %v, %s: %v", name, last, c.takes, o.From(last, netip.MustParseAddr(c.takes)), c.cuts, o.From(last, netip.MustParseAddr(c.cuts)))
			}
		}
	}

	// not carried, the answer is ChatGPT's, byte for byte
	far := skydiveFar(t)
	skydiveUp(t, nil)
	skydiveOn(t)
	p, _, ok := provider.Resolve("codex/sd-fast")
	if !ok {
		t.Fatal("no Codex")
	}
	var s skydiveRelays
	defer s.end()
	if got, err := s.carry(at("127.0.0.1:5000", "127.0.0.1:3425", "X-Forwarded-For", "203.0.113.5"), &candidate{p: p}, []byte(far.says)); err != nil || string(got) != far.says || len(s.on) != 0 {
		t.Errorf("behind a tunnel: %v %s", err, got)
	}
	// one elsewhere has OpenAI's addresses after the gateway's, which take
	// nothing but its own packets
	got, err := s.carry(at("192.0.2.9:5000", "127.0.0.1:3425"), &candidate{p: p}, []byte(far.says))
	if err != nil {
		t.Fatal(err)
	}
	cands := skydiveCandidates(t, got)
	if len(cands) != 4 || cands[1] != "udp "+far.udp || cands[3] != "tcp "+far.tcp || !strings.HasPrefix(cands[0], "udp ") || cands[0] == "udp "+far.udp || !strings.HasPrefix(cands[2], "udp ") {
		t.Fatalf("one elsewhere is told %v", cands)
	}
	if skydiveReaches(t, strings.TrimPrefix(cands[0], "udp "), 300*time.Millisecond) {
		t.Error("another's packets went through")
	}
}

// A session goes out by the proxy its offer took: the user's own carries
// all of it, over TCP, and one found on the system carries TCP while UDP is
// tried beside it.
func TestSkydiveOut(t *testing.T) {
	codexSignedIn(t)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	// at a name no proxy stands in front of on loopback; nothing asks it
	was := provider.CodexBase
	provider.CodexBase = "https://chatgpt.test/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	skydiveOn(t)
	base, _, ok := provider.Resolve("codex/sd-fast")
	if !ok {
		t.Fatal("no Codex")
	}

	var asked atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		out, err := net.Dial("tcp", r.Host)
		if err != nil || r.Method != http.MethodConnect {
			http.Error(w, "no", http.StatusBadGateway)
			return
		}
		defer out.Close()
		in, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer in.Close()
		_, _ = io.WriteString(in, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { _, _ = io.Copy(out, in); out.Close() }()
		_, _ = io.Copy(in, out)
	}))
	t.Cleanup(proxy.Close)
	r := httptest.NewRequest("POST", "/realtime/sd", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	through := func(choice string) (*skydiveMedia, []string) {
		t.Helper()
		var s skydiveRelays
		far, p := skydiveFar(t), base
		p.Proxy = choice
		got, err := s.carry(r, &candidate{p: p}, []byte(far.says))
		if err != nil {
			t.Fatal(err)
		}
		defer s.end()
		names := skydiveNames(t, got)
		if !skydiveReaches(t, names[0], 20*time.Second) {
			t.Errorf("through %q: nothing came back", choice)
		}
		return far, names
	}
	direct, both := through("direct")
	if asked.Load() != 0 || direct.byUDP.Load() == 0 {
		t.Errorf("going direct: the proxy was asked %d times, %d packets over UDP", asked.Load(), direct.byUDP.Load())
	}
	far, tcp := through(proxy.URL)
	if asked.Load() == 0 || far.byUDP.Load() != 0 || len(tcp)*2 != len(both) {
		t.Errorf("by the account's proxy: asked %d times, %d packets over UDP, told %v where going direct tells %v", asked.Load(), far.byUDP.Load(), tcp, both)
	}
	n := asked.Load()
	st := settings.Load()
	st.Proxy = proxy.URL
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if far, _ := through(""); asked.Load() == n || far.byUDP.Load() != 0 {
		t.Errorf("by magpie's proxy: asked %d times more, %d packets over UDP", asked.Load()-n, far.byUDP.Load())
	}
}

// What the log says of a session that is over names the account and how
// much went through, and why nothing did.
func TestSkydiveCarriedLine(t *testing.T) {
	st := skyrelay.Stats{Why: "closed", For: 90*time.Second + time.Millisecond, Out: 5 << 20, In: 3 << 10, Via: "tcp 192.0.2.1:443"}
	for want, c := range map[string]struct {
		st      skyrelay.Stats
		proxied bool
	}{
		"a session on a ended after 1m30s (closed): 5120 KB sent and 3 KB received over tcp 192.0.2.1:443, through the proxy": {st, true},
		"a session on a ended after 1m30s (closed): 5120 KB sent and 3 KB received over tcp 192.0.2.1:443":                    {st, false},
		"a session on a ended after 0s (the client is gone): its client sent nothing through the gateway; if it is on another computer, a firewall may hold its UDP": {
			skyrelay.Stats{Why: "the client is gone"}, false},
		"a session on a ended after 0s (closed): OpenAI answered none of the 2 KB sent; last error: tcp x: no": {
			skyrelay.Stats{Why: "closed", Out: 2048, FarError: "tcp x: no"}, true},
	} {
		if got := skydiveCarried("a", c.proxied, c.st); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
