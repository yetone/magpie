package netproxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// upH2 is an HTTP/2 server answering a request with the address it came
// from, once its body is read whole; one to /hold reads nothing of it
// until let is closed. conns counts the connections made to it.
func upH2(t *testing.T) (srv *httptest.Server, conns *atomic.Int32, let chan struct{}) {
	t.Helper()
	conns, let = &atomic.Int32{}, make(chan struct{})
	srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hold" {
			select {
			case <-let:
			case <-r.Context().Done():
				return
			}
		}
		n, _ := io.Copy(io.Discard, r.Body)
		w.Header().Set("X-Conn", r.RemoteAddr)
		if n != r.ContentLength && r.ContentLength >= 0 {
			w.WriteHeader(http.StatusBadRequest)
		}
		io.WriteString(w, r.Proto)
	}))
	srv.EnableHTTP2 = true
	was := srv.Config.ConnContext
	srv.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		conns.Add(1)
		if was != nil {
			return was(ctx, c)
		}
		return ctx
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, conns, let
}

func upDispatch(t *testing.T) *dispatch {
	t.Helper()
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, ForceAttemptHTTP2: true, IdleConnTimeout: time.Minute}
	CalmHTTP2(tr)
	d := Dispatch(tr).(*dispatch)
	t.Cleanup(d.CloseIdleConnections)
	return d
}

// put posts size bytes and gives the connection they went on.
func put(d http.RoundTripper, url string, size int, wait time.Duration) (conn string, err error) {
	return putBody(d, url, bytes.NewReader(make([]byte, size)), size, wait)
}

func putBody(d http.RoundTripper, url string, body io.Reader, size int, wait time.Duration) (conn string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", url, body)
	req.ContentLength = int64(size)
	res, err := d.RoundTrip(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err == nil && (res.StatusCode != 200 || string(b) != "HTTP/2.0") {
		err = &http.ProtocolError{ErrorString: res.Status + " " + string(b)}
	}
	return res.Header.Get("X-Conn"), err
}

// counted is a body telling how much of it was taken to be sent.
type counted struct {
	io.Reader
	n atomic.Int64
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// A body going up on an HTTP/2 connection whose window another has used
// up waits for that one: dozens of agents' at once took 38s to send what
// a connection of its own took under a second for (cxzlw on Discord). Two
// large bodies don't share a connection while either is going up.
func TestUploadsDontShareAConnection(t *testing.T) {
	srv, conns, let := upH2(t)
	d := upDispatch(t)
	const window = 1 << 20 // Go's server's for a connection
	const large = 4 * window

	held := make(chan string, 1)
	body := &counted{Reader: bytes.NewReader(make([]byte, large))}
	go func() {
		conn, err := putBody(d, srv.URL+"/hold", body, large, time.Minute)
		if err != nil {
			t.Errorf("the held upload: %v", err)
		}
		held <- conn
	}()
	waitFor(t, func() bool { return body.n.Load() >= window }, "the first upload has the window used up")

	second, err := put(d, srv.URL, large, 20*time.Second)
	if err != nil {
		t.Fatalf("a second upload waited for the first: %v", err)
	}
	if again, err := put(d, srv.URL, large, 20*time.Second); err != nil || again != second {
		t.Errorf("a third, after the second: on %s, %v; want the second's connection %s", again, err, second)
	}
	if small, err := put(d, srv.URL, 100, 20*time.Second); err != nil || small != second {
		t.Errorf("a small one: on %s, %v; want %s, which no upload is on", small, err, second)
	}
	close(let)
	if first := <-held; first == second {
		t.Errorf("both went on %s", first)
	}
	if n := conns.Load(); n != 2 {
		t.Errorf("%d connections, want 2", n)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.up) != 0 {
		t.Errorf("uploads still counted: %v", d.up)
	}
}

// Requests one after another, large or not, stay on one connection.
func TestUploadsInTurnReuseTheConnection(t *testing.T) {
	srv, conns, _ := upH2(t)
	d := upDispatch(t)
	for i, size := range []int{2 << 20, 10, 2 << 20, laneBody, 0} {
		if _, err := put(d, srv.URL, size, 20*time.Second); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if n := conns.Load(); n != 1 {
		t.Errorf("%d connections for requests in turn, want 1", n)
	}
}

// Uploads past laneMost share the lanes, and a burst makes no more
// connections than it has requests.
func TestUploadsShareLanesPastTheMost(t *testing.T) {
	d := &dispatch{}
	req, _ := http.NewRequest("POST", "https://vendor.test/v1", bytes.NewReader(make([]byte, laneBody)))
	var ends []func()
	for i := range 2 * laneMost {
		r, sent := d.lane(route{}, req)
		if r.lane != i%laneMost {
			t.Fatalf("upload %d on lane %d, want %d", i, r.lane, i%laneMost)
		}
		ends = append(ends, sent)
	}
	for _, end := range ends {
		end()
		end() // once only
	}
	if len(d.up) != 0 {
		t.Errorf("uploads still counted: %v", d.up)
	}

	srv, conns, _ := upH2(t)
	all := upDispatch(t)
	const n = 24
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			if _, err := put(all, srv.URL, 1<<20, 50*time.Second); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := conns.Load(); got > n {
		t.Errorf("%d connections for %d uploads", got, n)
	}
}

// A request that gets nowhere is not counted as going up, and one of
// HTTP/1.1, or without a body, has no lane.
func TestLaneOfARequestThatFails(t *testing.T) {
	d := upDispatch(t)
	if _, err := put(d, "https://127.0.0.1:1/", 1<<20, 10*time.Second); err == nil {
		t.Fatal("answered by nobody")
	}
	if len(d.up) != 0 {
		t.Errorf("still counted: %v", d.up)
	}
	get, _ := http.NewRequest("GET", "https://vendor.test/v1", nil)
	plain, _ := http.NewRequest("POST", "http://vendor.test/v1", strings.NewReader(strings.Repeat("x", laneBody)))
	post, _ := http.NewRequest("POST", "https://vendor.test/v1", strings.NewReader(strings.Repeat("x", laneBody)))
	for _, c := range []struct {
		name string
		r    route
		req  *http.Request
	}{{"a GET", route{}, get}, {"plain HTTP", route{}, plain}, {"HTTP/1.1", route{h1: true}, post}} {
		if r, sent := d.lane(c.r, c.req); sent != nil || r != c.r {
			t.Errorf("%s was given a lane: %+v", c.name, r)
		}
	}
}
