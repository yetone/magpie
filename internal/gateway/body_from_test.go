package gateway

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// AdamLin on Discord: Codex → a second magpie → Cloudflare Tunnel → this
// magpie, 408 after 2m8s with 262.9 KB of 13.9 MB read, and the answer
// said only that the body was "still arriving from the client". The
// second magpie reached this one as an OpenAI-compatible URL, so each
// turn came whole and uncompressed through the tunnel, at about 2 KB/s.
// The 408 says which hop it came through (forwarding headers by name, no
// address), whether it came compressed or from a magpie, its pace and
// how long the rest would take at it, and, for an uncompressed body
// through a proxy, the Remote magpie provider that would compress it.
// The held report says the same.
func TestSlowBody408SaysItsHop(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("MAGPIE_TRUST_PROXY", "1") // cloudflared on this computer, as the reporter's
	unroutedLimits(t, 20*time.Millisecond, 1500*time.Millisecond)
	s, _ := slowEyed(t, 0)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	// 40 bytes a second for 400 bytes: ten seconds, far past unroutedMost
	body := unroutedHi + strings.Repeat(" ", 400-len(unroutedHi))
	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	fmt.Fprintf(conn, "POST /v1/chat/completions HTTP/1.1\r\nHost: 127.0.0.1\r\nUser-Agent: codex_cli_rs/0.80.0\r\nCf-Connecting-Ip: 203.0.113.7\r\nCf-Ray: 8f00aa-HKG\r\nX-Forwarded-For: 203.0.113.7\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n", len(body))
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for i := 0; i < len(body); i++ {
			select {
			case <-stop:
				return
			case <-time.After(25 * time.Millisecond):
			}
			if _, err := conn.Write([]byte{body[i]}); err != nil {
				return
			}
		}
	}()

	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusRequestTimeout {
		t.Fatalf("a body still arriving was answered %d %s", res.StatusCode, b)
	}
	for _, want := range []string{
		"sent from this computer through a proxy or tunnel (X-Forwarded-For, Cf-Connecting-IP, Cf-Ray), uncompressed; read: ",
		" bytes/s, about ", "more at that pace",
		"as a Remote magpie provider rather than an OpenAI-compatible URL",
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the 408 doesn't say %q: %s", want, b)
		}
	}
	if strings.Contains(string(b), "203.0.113.7") || strings.Contains(string(b), "8f00aa") {
		t.Errorf("the 408 says a forwarded value, not only its header's name: %s", b)
	}

	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		for _, r := range routesOf(s, "") {
			if r.Held == "" {
				continue
			}
			text, err := HeldReport(r.Held)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(text, "body from: sent from this computer through a proxy or tunnel (X-Forwarded-For, Cf-Connecting-IP, Cf-Ray), uncompressed\n") {
				t.Errorf("the report doesn't say where the body came from:\n%.1500s", text)
			}
			if !strings.Contains(text, "more at that pace") {
				t.Errorf("the report doesn't say the body's pace:\n%.1500s", text)
			}
			if strings.Contains(text, "203.0.113.7") {
				t.Errorf("the report says a forwarded address")
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no route names the report")
		}
	}
}

// The sibling 408, a body that stopped coming for the socket's idle
// limit, says the same: its hop, what had come, and the advice.
func TestStalledBody408SaysItsHop(t *testing.T) {
	t.Setenv("MAGPIE_TRUST_PROXY", "1")
	unroutedLimits(t, 20*time.Millisecond, time.Minute)
	s, _ := slowEyed(t, 0)
	s.requestLimits.readTimeout = 200 * time.Millisecond
	srv := httptest.NewServer(s.Front())
	defer srv.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	body := unroutedHi + strings.Repeat(" ", 4<<10)
	fmt.Fprintf(conn, "POST /v1/chat/completions HTTP/1.1\r\nHost: localhost\r\nCf-Connecting-Ip: 203.0.113.7\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body)+1, body)
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusRequestTimeout {
		t.Fatalf("a stalled body was answered %d %s", res.StatusCode, b)
	}
	for _, want := range []string{
		"request body read timed out: nothing came for 200ms (sent from this computer through a proxy or tunnel (Cf-Connecting-IP), uncompressed; read: ",
		"as a Remote magpie provider",
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the 408 doesn't say %q: %s", want, b)
		}
	}
}

// Who sent it and how decide what is said: another magpie, a compressed
// body and one from an agent on this computer get no Remote magpie
// advice; an address is never said, only this computer, this network or
// the internet.
func TestBodyFromSaid(t *testing.T) {
	// Control which addresses are local so the test does not depend on the
	// host's interfaces (#10852).
	heldOwnAddrs(t, func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.0.2.9"), Mask: net.CIDRMask(24, 32)}}, nil
	})
	req := func(addr string, h ...string) *http.Request {
		r := httptest.NewRequest("POST", "/v1/responses", nil)
		r.RemoteAddr = addr
		for i := 0; i+1 < len(h); i += 2 {
			r.Header.Set(h[i], h[i+1])
		}
		return r
	}
	for _, c := range []struct {
		name string
		r    *http.Request
		said string
		hint bool
	}{
		{"agent here", req("127.0.0.1:5000", "User-Agent", "codex_cli_rs/0.80.0"), "sent from this computer, uncompressed", false},
		{"agent on local interface", req("192.0.2.9:5000", "User-Agent", "codex_cli_rs/0.80.0"), "sent from this computer, uncompressed", false},
		{"agent on the LAN", req("192.168.1.5:5000"), "sent from this network, uncompressed", true},
		{"agent online", req("1.1.1.1:5000"), "sent from the internet, uncompressed", true},
		{"through a tunnel", req("127.0.0.1:5000", "Cf-Connecting-Ip", "1.1.1.1"), "sent from this computer through a proxy or tunnel (Cf-Connecting-IP), uncompressed", true},
		{"identity", req("192.168.1.5:5000", "Content-Encoding", "identity"), "sent from this network, uncompressed", true},
		{"zstd", req("192.168.1.5:5000", "Content-Encoding", "zstd"), "sent from this network, zstd-compressed", false},
		{"a magpie", req("192.168.1.5:5000", "User-Agent", "magpie/0.1.6067"), "sent by another magpie from this network, uncompressed", false},
	} {
		f := bodyFromOf(c.r)
		if got := f.said(); got != c.said {
			t.Errorf("%s: said %q, want %q", c.name, got, c.said)
		}
		if f.remoteHint() != c.hint {
			t.Errorf("%s: Remote magpie advice %v, want %v", c.name, f.remoteHint(), c.hint)
		}
	}
}

// The pace is from the first byte to the last, and the rest's time at it
// is rounded to the minute past one: the reporter's 262.9 KB of 13.9 MB
// over two minutes is about two hours more, which no longer wait covers.
func TestBodyPace(t *testing.T) {
	first := time.Unix(1000, 0).UnixNano()
	for _, c := range []struct {
		n, d int64
		span time.Duration
		want string
	}{
		{269210, 14544626, 128 * time.Second, "2.1 KB/s, about 1h53m more at that pace"},
		{1000, 2000, 10 * time.Second, "100 bytes/s, about 10s more at that pace"},
		{1000, 1000 + 100*40, 10 * time.Second, "100 bytes/s, about 40s more at that pace"},
		{1000, -1, 10 * time.Second, "100 bytes/s"},
		{1000, 2000, 500 * time.Millisecond, ""},
		{0, 2000, 10 * time.Second, ""},
	} {
		if got := bodyPace(c.n, c.d, first, first+int64(c.span)); got != c.want {
			t.Errorf("bodyPace(%d, %d, %v) = %q, want %q", c.n, c.d, c.span, got, c.want)
		}
	}
}
