package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

// On a warm HTTP/2 connection the transport can read the entire body
// and probe EOF before it has window space to send the last chunk (#10548).
func TestStallFinalChunk(t *testing.T) {
	old := bodyStall
	bodyStall = 400 * time.Millisecond
	defer func() { bodyStall = old }()
	release := make(chan struct{})
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			return
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	srv.EnableHTTP2 = true
	srv.Config.HTTP2 = &http.HTTP2Config{MaxReadFrameSize: 512 << 10, MaxReceiveBufferPerStream: 64 << 10}
	srv.StartTLS()
	defer srv.Close()
	defer close(release)
	c := srv.Client()
	c.Transport = stallGuard{next: c.Transport}
	c.Timeout = 5 * time.Second
	res, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.ProtoMajor != 2 {
		t.Fatal("expected HTTP/2")
	}
	var reused atomic.Bool
	ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
		GotConn: func(i httptrace.GotConnInfo) { reused.Store(i.Reused) },
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, bytes.NewReader(make([]byte, 512<<10)))
	if err != nil {
		t.Fatal(err)
	}
	req.GetBody = nil // observe the first attempt alone
	res, err = c.Do(req)
	if res != nil {
		res.Body.Close()
	}
	var stalled errUploadStalled
	if !reused.Load() || !errors.As(err, &stalled) {
		t.Fatalf("reused=%t, error=%v; want a stalled upload on the warm connection", reused.Load(), err)
	}
}

// Once the transport has written the body, waiting for the response
// headers belongs to the header timeout, even when the body is still open.
func TestStallAfterWrite(t *testing.T) {
	old := bodyStall
	bodyStall = 100 * time.Millisecond
	defer func() { bodyStall = old }()
	g := stallGuard{next: stallCloseTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return nil, err
		}
		if wrote := httptrace.ContextClientTrace(r.Context()).WroteRequest; wrote != nil {
			wrote(httptrace.WroteRequestInfo{})
		}
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(3 * bodyStall):
		}
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})}
	req, err := http.NewRequest(http.MethodPost, "http://vendor/", bytes.NewReader([]byte("body")))
	if err != nil {
		t.Fatal(err)
	}
	res, err := g.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}

// Some readers return the last bytes and EOF together. A timer from
// an earlier read must not cut this chunk short even if Stop lost a race.
func TestStallDataWithEOF(t *testing.T) {
	var fired atomic.Bool
	b := &stallBody{
		ReadCloser: io.NopCloser(iotest.DataErrReader(bytes.NewBufferString("ab"))),
		after:      time.Minute,
		onStall:    func() { fired.Store(true) },
	}
	defer b.Close()
	var p [1]byte
	if n, err := b.Read(p[:]); n != 1 || err != nil {
		t.Fatalf("first read = %d, %v", n, err)
	}
	old := b.chunk
	if n, err := b.Read(p[:]); n != 1 || err != io.EOF {
		t.Fatalf("final read = %d, %v", n, err)
	}
	b.fire(old)
	if fired.Load() || b.timer == nil || b.done {
		t.Fatal("expected only the final chunk to remain under watch")
	}
	b.fire(b.chunk)
	if !fired.Load() {
		t.Fatal("the final chunk did not trigger the watch")
	}
}
