package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// starvingVendor is an HTTP/2 vendor that has a small stream window and
// never reads a request's body, so it never sends WINDOW_UPDATE: it
// answers pings (Go's server does) and the sender is left in
// awaitFlowControl for good. @imty42 on X: a 535971ms net.send, 499 after
// 8m56s, on a connection the health ping called healthy.
func starvingVendor(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	vendor := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	vendor.EnableHTTP2 = true
	vendor.Config.HTTP2 = &http.HTTP2Config{MaxReceiveBufferPerConnection: 128 << 10, MaxReceiveBufferPerStream: 128 << 10}
	vendor.StartTLS()
	t.Cleanup(func() {
		close(release)
		vendor.Close()
	})
	return vendor
}

func TestBodyStalledByFlowControlIsGivenUp(t *testing.T) {
	fresh(t)
	var hits atomic.Int32
	vendor := starvingVendor(t, &hits)
	trustVendor(t, vendor)
	was := bodyStall
	bodyStall = 400 * time.Millisecond
	t.Cleanup(func() { bodyStall = was })
	s := New()
	t.Cleanup(s.client.CloseIdleConnections)
	body := []byte(`{"messages":[{"role":"user","content":"` + strings.Repeat("a", 512<<10) + `"}]}`)
	// the cap only keeps a failing run from hanging; a run that works
	// is far inside it
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, vendor.URL+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.client.Do(req)
	if err == nil {
		res.Body.Close()
		t.Fatalf("a body the vendor never took got a %d; want the stall to end the try", res.StatusCode)
	}
	if !strings.Contains(err.Error(), stalledWords) {
		t.Fatalf("error = %v (ctx: %v); want one saying %q", err, ctx.Err(), stalledWords)
	}
	if failure(http.StatusBadGateway, []byte(err.Error())) != failProxy {
		t.Fatalf("failure() = %q; the vendor never had the request, so nobody rests (%q)", failure(http.StatusBadGateway, []byte(err.Error())), failProxy)
	}
	// the request went again on a new connection: both tries reached the
	// vendor's handler (a first connection, still starved, would hold the
	// second try too)
	if n := hits.Load(); n != 2 {
		t.Fatalf("the vendor saw %d tries; want 2 (one, then one more on a new connection)", n)
	}
}

// A body the vendor reads slowly, each chunk taking longer than nothing
// but far less than the stall bound, is sent whole.
func TestBodySlowButMovingIsNotCut(t *testing.T) {
	fresh(t)
	vendor := h2Vendor(t, func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 4<<10)
		var n int
		for {
			k, err := r.Body.Read(buf)
			n += k
			if err != nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		fmt.Fprintf(w, "%d", n)
	})
	quickPings(t, vendor)
	was := bodyStall
	bodyStall = 20 * time.Second
	t.Cleanup(func() { bodyStall = was })
	s := New()
	t.Cleanup(s.client.CloseIdleConnections)
	body := bytes.Repeat([]byte("a"), 256<<10)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, vendor.URL+"/x", bytes.NewReader(body))
	res, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("a body that kept moving failed: %v", err)
	}
	defer res.Body.Close()
	got, _ := io.ReadAll(res.Body)
	if string(got) != fmt.Sprint(len(body)) {
		t.Fatalf("the vendor read %q bytes; want %d", got, len(body))
	}
}

// The clock runs while the transport holds a chunk, not while the body
// makes one, and stops when the write finishes.
func TestStallBodyClock(t *testing.T) {
	const after = 30 * time.Millisecond
	t.Run("a slow source is not a stall", func(t *testing.T) {
		fired := make(chan struct{}, 1)
		pr, pw := io.Pipe()
		b := &stallBody{ReadCloser: pr, after: after, onStall: func() { fired <- struct{}{} }}
		defer b.Close()
		go func() {
			for range 3 {
				time.Sleep(3 * after)
				pw.Write([]byte("x"))
			}
			pw.Close()
		}()
		// reads taking 3x the bound each: the clock only runs between them
		buf := make([]byte, 1)
		for {
			if _, err := b.Read(buf); err != nil {
				break
			}
			// consumed at once
		}
		b.halt() // WroteRequest
		select {
		case <-fired:
			t.Fatal("a source that was slow to make its chunks counted as a stall")
		case <-time.After(4 * after):
		}
	})
	t.Run("a held chunk is a stall", func(t *testing.T) {
		fired := make(chan struct{}, 1)
		b := &stallBody{ReadCloser: io.NopCloser(strings.NewReader("abcdef")), after: after, onStall: func() { fired <- struct{}{} }}
		defer b.Close()
		if _, err := b.Read(make([]byte, 2)); err != nil {
			t.Fatal(err)
		}
		select {
		case <-fired:
		case <-time.After(30 * time.Second):
			t.Fatal("a chunk the sender held never ended the try")
		}
	})
	t.Run("finishing the write stops it", func(t *testing.T) {
		fired := make(chan struct{}, 1)
		b := &stallBody{ReadCloser: io.NopCloser(strings.NewReader("ab")), after: after, onStall: func() { fired <- struct{}{} }}
		defer b.Close()
		buf := make([]byte, 8)
		for {
			if _, err := b.Read(buf); err != nil {
				break
			}
		}
		b.halt() // WroteRequest
		select {
		case <-fired:
			t.Fatal("a body read to its end was cut afterwards")
		case <-time.After(4 * after):
		}
	})
}

// The MCP relay's client is a sender of request bodies over HTTP/2 too: a
// remote MCP server that never opens its window is given up the same way.
func TestMCPRelayBodyStalledIsGivenUp(t *testing.T) {
	var hits atomic.Int32
	vendor := starvingVendor(t, &hits)
	was := bodyStall
	bodyStall = 400 * time.Millisecond
	t.Cleanup(func() { bodyStall = was })
	pool := x509.NewCertPool()
	pool.AddCert(vendor.Certificate())
	c := &http.Client{Transport: mcpTransport(&tls.Config{RootCAs: pool, ServerName: "127.0.0.1"})}
	t.Cleanup(c.CloseIdleConnections)
	body := []byte(`{"jsonrpc":"2.0","params":"` + strings.Repeat("a", 512<<10) + `"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, vendor.URL+"/mcp", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Do(req)
	if err == nil {
		res.Body.Close()
		t.Fatalf("a body the server never took got a %d", res.StatusCode)
	}
	if !strings.Contains(err.Error(), stalledWords) {
		t.Fatalf("error = %v (ctx: %v); want one saying %q", err, ctx.Err(), stalledWords)
	}
}

// A stalled upload's try is cancelled and the connection it was on was
// closed whole: over HTTP/2 that connection also carried replies already
// streaming to other requests, which died with it ("http2: client
// connection force closed via ClientConn.Close") while the vendor never
// even saw the end of the stalled body (#7182). This one is on a transport
// that isn't magpie's; TestStalledUploadRetiresItsConnection is on it.
func TestStalledUploadLeavesOtherStreamsOnTheConnection(t *testing.T) {
	was := bodyStall
	bodyStall = 300 * time.Millisecond
	t.Cleanup(func() { bodyStall = was })

	addrs := make(chan string, 2)
	release := make(chan struct{})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addrs <- r.RemoteAddr
		if r.URL.Path == "/stream" {
			io.WriteString(w, "first\n")
			w.(http.Flusher).Flush()
			select {
			case <-release:
				io.WriteString(w, "tail\n")
			case <-r.Context().Done():
			}
			return
		}
		<-r.Context().Done()
	}))
	server.EnableHTTP2 = true
	server.Config.HTTP2 = &http.HTTP2Config{MaxReceiveBufferPerConnection: 128 << 10, MaxReceiveBufferPerStream: 128 << 10}
	server.StartTLS()
	t.Cleanup(func() {
		closeIfOpen(release)
		server.Close()
	})
	client := server.Client()
	client.Transport = stallGuard{next: client.Transport}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	get, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/stream", nil)
	stream, err := client.Do(get)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	if stream.ProtoMajor != 2 {
		t.Fatalf("expected HTTP/2, got %s", stream.Proto)
	}
	br := bufio.NewReader(stream.Body)
	first, err := br.ReadString('\n')
	if err != nil || first != "first\n" {
		t.Fatalf("first = %q, %v", first, err)
	}
	post, _ := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/upload", io.NopCloser(bytes.NewReader(make([]byte, 512<<10))))
	upload, err := client.Do(post)
	if upload != nil {
		upload.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), stalledWords) {
		t.Fatalf("upload should end with %q: %v", stalledWords, err)
	}
	a, b := <-addrs, <-addrs
	if a != b {
		t.Fatalf("not multiplexed: %s versus %s", a, b)
	}
	close(release)
	tail, err := br.ReadString('\n')
	if err != nil || tail != "tail\n" {
		t.Fatalf("the reply on the same connection died with the stalled upload: %q, %v", tail, err)
	}
}

// The gateway's own transport, which pools its HTTP/2 connections itself:
// a reply streaming on the connection an upload stalls on goes on to its
// end, the upload is sent again on another, and so is the request after
// it, though the first connection is still open with that reply on it
// (#7182).
func TestStalledUploadRetiresItsConnection(t *testing.T) {
	fresh(t)
	was := bodyStall
	bodyStall = 400 * time.Millisecond
	t.Cleanup(func() { bodyStall = was })
	release := make(chan struct{})
	type hit struct{ path, addr string }
	hits := make(chan hit, 8)
	var uploads atomic.Int32
	vendor := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits <- hit{r.URL.Path, r.RemoteAddr}
		switch {
		case r.URL.Path == "/stream":
			io.WriteString(w, "first\n")
			w.(http.Flusher).Flush()
			select {
			case <-release:
				io.WriteString(w, "tail\n")
			case <-r.Context().Done():
			}
		case r.URL.Path == "/upload" && uploads.Add(1) == 1:
			<-r.Context().Done() // never reads the body
		default:
			n, _ := io.Copy(io.Discard, r.Body)
			fmt.Fprint(w, n)
		}
	}))
	vendor.EnableHTTP2 = true
	vendor.Config.HTTP2 = &http.HTTP2Config{MaxReceiveBufferPerConnection: 128 << 10, MaxReceiveBufferPerStream: 128 << 10}
	vendor.StartTLS()
	t.Cleanup(func() {
		closeIfOpen(release)
		vendor.Close()
	})
	trustVendor(t, vendor)
	s := New()
	t.Cleanup(s.client.CloseIdleConnections)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	send := func(method, path string, body []byte) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, vendor.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res, err := s.client.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if res.ProtoMajor != 2 {
			t.Fatalf("%s: %s; want HTTP/2", path, res.Proto)
		}
		return res
	}
	stream := send(http.MethodGet, "/stream", nil)
	defer stream.Body.Close()
	br := bufio.NewReader(stream.Body)
	if first, err := br.ReadString('\n'); err != nil || first != "first\n" {
		t.Fatalf("first = %q, %v", first, err)
	}
	on := (<-hits).addr
	body := bytes.Repeat([]byte("a"), 512<<10)
	for _, path := range []string{"/upload", "/after"} {
		res := send(http.MethodPost, path, body)
		got, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(got) != fmt.Sprint(len(body)) {
			t.Fatalf("%s: the vendor read %q bytes; want %d", path, got, len(body))
		}
	}
	if h := <-hits; h.path != "/upload" || h.addr != on {
		t.Fatalf("the upload's first try was %v; want it on the stream's connection, %s", h, on)
	}
	for _, path := range []string{"/upload", "/after"} {
		if h := <-hits; h.path != path || h.addr == on {
			t.Fatalf("then came %v; want %s, on a connection no upload stalled on (%s)", h, path, on)
		}
	}
	close(release)
	if tail, err := br.ReadString('\n'); err != nil || tail != "tail\n" {
		t.Fatalf("the reply on the stalled upload's connection ended with it: %q, %v", tail, err)
	}
}

func closeIfOpen(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}
