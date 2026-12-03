package plugin

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// resetting is a server that takes a request's head and resets the
// connection without a reply, as a middlebox that cuts a connection does.
func resetting(t *testing.T) string {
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
