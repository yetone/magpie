package duplex

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// front is a server that passes every request on to service.
func front(t *testing.T, service http.Handler, wrap func(http.Handler) http.Handler) *httptest.Server {
	t.Helper()
	back := httptest.NewServer(service)
	t.Cleanup(back.Close)
	u, _ := url.Parse(back.URL)
	tr := &http.Transport{}
	t.Cleanup(tr.CloseIdleConnections)
	p := &httputil.ReverseProxy{
		Transport:     tr,
		Rewrite:       func(pr *httputil.ProxyRequest) { pr.SetURL(u) },
		FlushInterval: -1,
	}
	srv := httptest.NewServer(wrap(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { Serve(p, rw, r) })))
	t.Cleanup(srv.Close)
	return srv
}

func asIs(h http.Handler) http.Handler { return h }

// #6370: the reply starts before the transport has read the request's end,
// and goes on to its own.
func TestStreamOutlivesTheRequestsLastRead(t *testing.T) {
	l := testenv.NewLateEnd(t)
	l.Check(front(t, l.Service(), l.Front).URL)
}

// A service that starts to answer with half the request read still gets
// the other half, and the client the answer's start before it sends it.
func TestServiceAnswersBeforeTheRequestEnds(t *testing.T) {
	srv := front(t, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(rw)
		rc.EnableFullDuplex()
		fmt.Fprint(rw, "go on\n")
		rc.Flush()
		b, err := io.ReadAll(r.Body)
		fmt.Fprintf(rw, "%s %v\n", b, err)
	}), asIs)
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(20 * time.Second))
	fmt.Fprint(c, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\nhello")
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatalf("no answer while the request is open: %v", err)
	}
	body := bufio.NewReader(res.Body)
	if l, err := body.ReadString('\n'); l != "go on\n" {
		t.Fatalf("the answer's start: %q %v", l, err)
	}
	fmt.Fprint(c, "world")
	if l, err := body.ReadString('\n'); l != "helloworld <nil>\n" {
		t.Errorf("the service got %q (%v), want the whole request", l, err)
	}
}

// A service that answers and never reads the request (a refusal) leaves
// the client's connection good for the next one.
func TestRequestLeftUnreadKeepsTheConnection(t *testing.T) {
	srv := front(t, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(rw, "ok")
			return
		}
		c, _, err := http.NewResponseController(rw).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		fmt.Fprint(c, "HTTP/1.1 413 Too Large\r\nContent-Length: 2\r\n\r\nno")
		io.Copy(io.Discard, c)
	}), asIs)
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(20 * time.Second))
	in := bufio.NewReader(c)
	answer := func(want string) {
		t.Helper()
		res, err := http.ReadResponse(in, nil)
		if err != nil {
			t.Fatalf("want %q: %v", want, err)
		}
		if b, err := io.ReadAll(res.Body); string(b) != want {
			t.Fatalf("%s: %q (%v), want %q", res.Status, b, err, want)
		}
	}
	fmt.Fprint(c, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\nhello")
	answer("no")
	// the rest comes once the proxy is done with the reply; sooner only
	// makes the test easier to pass
	time.Sleep(100 * time.Millisecond)
	fmt.Fprint(c, "world")
	fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	answer("ok")
}
