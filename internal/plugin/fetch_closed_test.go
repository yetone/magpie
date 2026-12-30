package plugin

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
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
	res, err := Fetch(ctx, FetchRequest{Provider: "magpie-opencode-free", Bare: true, URL: "http://" + addr + "/inference/openai/v1/chat/completions",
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

// A chat cut after its first event keeps that event and names the host
// reached by the fetch hook, including a cloned reply (#9069)
func TestPluginStreamResetSaysWhose(t *testing.T) {
	sandbox(t)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(k, "")
	}
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	Restart()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	src := `export default async () => ({
  auth: {
    provider: "streamco",
    methods: [{ type: "api", label: "API key" }],
    loader: async () => ({
      async fetch(url, init) {
        const u = new URL(url)
        const mode = u.searchParams.get("mode")
        if (mode === "distinct" || mode === "unknown") {
          const res = new Response(new ReadableStream({
            pull(c) { c.error(Object.assign(new Error("plugin stream failed"), { code: mode === "distinct" ? "EDECODE" : "ECONNRESET" })) },
          }))
          if (mode === "distinct") Object.defineProperty(res, "url", { value: u.href })
          return res
        }
        const res = await fetch(u.searchParams.get("upstream"), init)
        return u.searchParams.get("mode") === "clone" ? res.clone() : res
      },
    }),
  },
})
`
	file := filepath.Join(t.TempDir(), "index.js")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, file); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "streamco", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"direct", "hook", "clone", "redirect"} {
		t.Run(mode, func(t *testing.T) {
			cut, end := context.WithCancel(ctx)
			const first = "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/redirect" {
					http.Redirect(w, r, "http://"+strings.ReplaceAll(r.Host, "localhost", "127.0.0.1")+"/stream", http.StatusFound)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Content-Length", "4096")
				io.WriteString(w, first)
				w.(http.Flusher).Flush()
				<-cut.Done()
				c, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					c.(*net.TCPConn).CloseWrite()
					c.Close()
				}
			}))
			t.Cleanup(srv.Close)
			t.Cleanup(end)
			upstream := srv.URL + "/stream"
			provider, target := "magpie-opencode-free", upstream
			if mode == "redirect" {
				target = strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/redirect"
			} else if mode != "direct" {
				provider = "streamco"
				target = "https://declared.invalid/chat?mode=" + mode + "&upstream=" + url.QueryEscape(upstream)
			}
			res, err := Fetch(ctx, FetchRequest{Provider: provider, Bare: provider == "magpie-opencode-free", URL: target, Method: "GET"})
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b := make([]byte, len(first))
			if _, err := io.ReadFull(res.Body, b); err != nil || string(b) != first {
				t.Fatalf("first event = %q, %v", b, err)
			}
			end()
			rest, err := io.ReadAll(res.Body)
			if len(rest) != 0 || err == nil {
				t.Fatalf("cut stream = %q, %v", rest, err)
			}
			want := "The socket connection was closed unexpectedly — 127.0.0.1 or something on the way there (a proxy, VPN or firewall) closed the connection partway through its reply"
			if !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "verbose") || strings.Contains(err.Error(), "declared.invalid") {
				t.Errorf("stream error = %v\nwant it to say %q", err, want)
			}
		})
	}
	for _, mode := range []string{"distinct", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			res, err := Fetch(ctx, FetchRequest{Provider: "streamco", URL: "https://declared.invalid/chat?mode=" + mode, Method: "GET"})
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if _, err := io.ReadAll(res.Body); err == nil || err.Error() != "plugin stream failed" {
				t.Fatalf("stream error = %v, want the plugin's own error", err)
			}
		})
	}
}
