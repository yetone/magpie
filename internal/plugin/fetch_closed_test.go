package plugin

import (
	"bytes"
	"context"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// resetting is a server that takes a request's head and resets the
// connection without a reply, as a middlebox that cuts a connection does.
func resetting(t *testing.T) string {
	return resetAfter(t, "")
}

// resetAfter is resetting, writing reply first: a reply's head and the
// start of its body, then closing, as a connection cut partway through a
// reply. That close is a FIN after the bytes, so the head is read before
// it whatever the timing; Bun fails the body read with ECONNRESET all
// the same.
func resetAfter(t *testing.T, reply string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				var got []byte
				buf := make([]byte, 4096)
				for !bytes.Contains(got, []byte("\r\n\r\n")) {
					n, err := c.Read(buf)
					if err != nil {
						break
					}
					got = append(got, buf[:n]...)
				}
				if reply != "" {
					c.Write([]byte(reply))
					c.(*net.TCPConn).CloseWrite()
					io.Copy(io.Discard, c) // until the client gives up on the body
					c.Close()
					return
				}
				c.(*net.TCPConn).SetLinger(0) // an RST, not a FIN
				c.Close()
			}(c)
		}
	}()
	return ln.Addr().String()
}

// A fetch whose connection is reset before a reply says whose it was,
// after Bun's code and words, which the gateway matches; Bun's advice to
// pass `verbose: true` to fetch() is the plugin's code's, not the
// user's, and goes. A model test said only Bun's words (L_8ang on X).
func TestPluginFetchResetSaysWhose(t *testing.T) {
	sandbox(t)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(k, "")
	}
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	Restart()
	addr := resetting(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// a provider no plugin claims, as Zen's free tier is sent
	res, err := Fetch(ctx, FetchRequest{Provider: "magpie-opencode-free", URL: "http://" + addr + "/inference/openai/v1/chat/completions",
		Method: "POST", Headers: map[string]string{"content-type": "application/json"}, Body: []byte(`{"model":"m"}`)})
	if err == nil {
		res.Body.Close()
		t.Fatalf("got %d, want the reset", res.StatusCode)
	}
	// Bun 1.4.5 heads its message "ECONNRESET: ", 1.4.2 doesn't
	want := "The socket connection was closed unexpectedly — 127.0.0.1 or something on the way there (a proxy, VPN or firewall) closed the connection before it answered"
	if !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "verbose") {
		t.Errorf("err = %v\nwant it to say %q", err, want)
	}
}

// A plugin's usage read whose connection is reset says whose it was, as
// a gateway fetch does, before the reply and partway through it: the
// card said only Bun's words, and read like WorkBuddy refusing the
// account (ljq906416 on X). The read here fails in the hook, as the fake
// lets the reset through; WorkBuddy's plugin hands the same message back
// as its reading's error.
func TestPluginUsageResetSaysWhose(t *testing.T) {
	sandbox(t)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(k, "")
	}
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	before := resetting(t)
	partway := resetAfter(t, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 4096\r\n\r\n{\"windows\":[")
	t.Setenv("FAKE_USAGE", "http://"+before+"/usage")
	Restart()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "fakeco", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, addr, said string }{
		{"before the reply", before, "before it answered"},
		{"partway through it", partway, "partway through its reply"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// the hook reads $FAKE_USAGE at each reading
			t.Setenv("FAKE_USAGE", "http://"+c.addr+"/usage")
			Restart()
			u, err := AccountUsage(ctx, "fakeco", "")
			if err == nil {
				t.Fatalf("usage read: %+v, want the reset", u)
			}
			want := "The socket connection was closed unexpectedly — 127.0.0.1 or something on the way there (a proxy, VPN or firewall) closed the connection " + c.said
			if !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "verbose") {
				t.Errorf("err = %v\nwant it to say %q", err, want)
			}
		})
	}
}
