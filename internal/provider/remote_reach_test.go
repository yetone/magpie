package provider

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"
)

// dialErr is net/http's error for a connection to addr never made, as Go
// words it: a url.Error over the dial's net.OpError.
func dialErr(addr string, why error) error {
	a, _ := net.ResolveTCPAddr("tcp", addr)
	var at net.Addr
	if a != nil {
		at = a
	}
	return &url.Error{Op: "Post", URL: "http://" + addr + "/v1/chat/completions", Err: &net.OpError{Op: "dial", Net: "tcp", Addr: at, Err: why}}
}

// EKvan on Discord: `dial tcp 192.168.1.159:3425: i/o timeout` from a
// Remote magpie on a mini host said nothing of what to check there. Each
// way a connection isn't had is told what to check, with the host and
// port Go dialled, on macOS's, Linux's and Windows' words alike.
func TestRemoteReachHintByKind(t *testing.T) {
	p := Provider{ID: "lyk231029", Name: "远程迷你主机", Preset: RemoteMagpiePreset, Anthropic: "http://192.168.1.159:3425"}
	for _, c := range []struct {
		name string
		err  error
		kind Unreach
		says []string
	}{
		{"timeout", dialErr("192.168.1.159:3425", errors.New("i/o timeout")), UnreachSilent,
			[]string{"192.168.1.159 didn't answer on port 3425", "firewall", "off or asleep", "Share on local network"}},
		{"windows timeout", dialErr("192.168.1.159:3425", errors.New("connectex: A connection attempt failed because the connected party did not properly respond after a period of time, or established connection failed because connected host has failed to respond.")), UnreachSilent,
			[]string{"didn't answer on port 3425"}},
		{"no route", dialErr("192.168.1.159:3425", errors.New("connect: no route to host")), UnreachSilent,
			[]string{"didn't answer"}},
		{"refused", dialErr("192.168.1.159:3425", errors.New("connect: connection refused")), UnreachRefused,
			[]string{"nothing on 192.168.1.159 takes connections on port 3425", "Share on local network", "listens on that computer only"}},
		{"windows refused", dialErr("192.168.1.159:3425", errors.New("connectex: No connection could be made because the target machine actively refused it.")), UnreachRefused,
			[]string{"takes connections"}},
		{"name", &url.Error{Op: "Post", URL: "http://mini.local:3425/v1/chat/completions", Err: &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "mini.local", IsNotFound: true}}}, UnreachName,
			[]string{"couldn't find mini.local", "IP address"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RemoteUnreach(c.err); got != c.kind {
				t.Fatalf("kind %q, want %q (%v)", got, c.kind, c.err)
			}
			h := WithRemoteReachHint(p, c.err)
			for _, w := range c.says {
				if !strings.Contains(h.Error(), w) {
					t.Errorf("%q doesn't say %q", h, w)
				}
			}
			// Go's own words come first, whole, and what it wraps is still found
			if !strings.HasPrefix(h.Error(), c.err.Error()+"; ") {
				t.Errorf("%q doesn't start with Go's words", h)
			}
			var op *net.OpError
			if !errors.As(h, &op) || !errors.Is(h, c.err) {
				t.Errorf("the hint hides what err wraps")
			}
			// told once, however often it passes by
			if again := WithRemoteReachHint(p, fmt.Errorf("x: %w", h)); strings.Count(again.Error(), "; ") != strings.Count(h.Error(), "; ") {
				t.Errorf("told twice: %q", again)
			}
		})
	}
}

// Only a connection never made to a Remote magpie is told so: one that
// broke after it was made reached the other magpie, a proxy's failure is
// the proxy's, and another provider's is its own.
func TestRemoteReachHintOnlyNeverConnected(t *testing.T) {
	remote := Provider{ID: "r", Preset: RemoteMagpiePreset, Anthropic: "http://192.168.1.159:3425"}
	for _, err := range []error{
		errors.New(`Post "http://192.168.1.159:3425/v1/chat/completions": EOF`),
		errors.New(`Post "http://192.168.1.159:3425/v1/chat/completions": read tcp 192.168.1.2:5000->192.168.1.159:3425: read: connection reset by peer`),
		errors.New(`Post "http://192.168.1.159:3425/v1/chat/completions": proxyconnect tcp: dial tcp 127.0.0.1:7890: connect: connection refused`),
		errors.New(`Post "http://192.168.1.159:3425/v1/chat/completions": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`),
		nil,
	} {
		if h := RemoteReachHint(remote, err); h != "" {
			t.Errorf("%v: told %q", err, h)
		}
	}
	other := Provider{ID: "relay", Anthropic: "http://192.168.1.159:3425"}
	if h := RemoteReachHint(other, dialErr("192.168.1.159:3425", errors.New("i/o timeout"))); h != "" {
		t.Errorf("another provider told %q", h)
	}
}

// A real refused connection on this computer's loopback (port 1, which no
// test can listen on) is read as refused, with the port the address has.
func TestRemoteReachOfRealRefusal(t *testing.T) {
	_, err := net.Dial("tcp", "127.0.0.1:1")
	if err == nil {
		t.Skip("something listens on port 1 here")
	}
	p := Provider{ID: "r", Preset: RemoteMagpiePreset, Anthropic: "http://127.0.0.1:1"}
	r := RemoteReachOf(p, &url.Error{Op: "Post", URL: "http://127.0.0.1:1/v1/models", Err: err})
	if r == nil || r.Kind != UnreachRefused || r.Host != "127.0.0.1" || r.Port != "1" {
		t.Fatalf("got %+v from %v", r, err)
	}
}
