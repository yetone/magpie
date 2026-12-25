package testenv

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// LateEnd is an event stream through a proxy whose transport is slow to
// read the end of the request's body: Service answers with one event and
// holds the reply open, and Front gives its request's body at once but
// holds the read after its last byte until that event has reached the
// client. A busy machine makes that pause by itself, now and then (#6370).
type LateEnd struct {
	t testing.TB
	// first: the client has the first event; read: the body's last read
	// is over; more: the service may send the second
	first, read, more chan struct{}
	once              sync.Once
}

func NewLateEnd(t testing.TB) *LateEnd {
	return &LateEnd{t: t, first: make(chan struct{}), read: make(chan struct{}), more: make(chan struct{})}
}

// Service is what the proxy passes the request on to.
func (l *LateEnd) Service() http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(rw, "data: first\n\n")
		http.NewResponseController(rw).Flush()
		select {
		case <-l.more:
			fmt.Fprint(rw, "data: second\n\n")
		case <-r.Context().Done():
			l.t.Errorf("the service's request ended before its stream did: %v", context.Cause(r.Context()))
		}
	})
}

// Front is proxy, given the body whose end is late.
func (l *LateEnd) Front(proxy http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		r.Body = &lateEnd{ReadCloser: r.Body, l: l, done: r.Context().Done()}
		proxy.ServeHTTP(rw, r)
	})
}

type lateEnd struct {
	io.ReadCloser
	l     *LateEnd
	done  <-chan struct{}
	ended bool
}

func (b *lateEnd) Read(p []byte) (int, error) {
	if b.ended {
		select {
		case <-b.l.first:
		case <-b.done:
		}
		defer b.l.once.Do(func() { close(b.l.read) })
		return b.ReadCloser.Read(p)
	}
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.ended, err = true, nil
	}
	return n, err
}

// Check posts to url, Front's, and wants both events.
func (l *LateEnd) Check(url string) {
	l.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(`{}`))
	if err != nil {
		l.t.Fatal(err)
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		l.t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	if !sc.Scan() || sc.Text() != "data: first" {
		l.t.Fatalf("%s: the first event: %q (%v)", res.Status, sc.Text(), sc.Err())
	}
	close(l.first)
	select {
	case <-l.read:
	case <-ctx.Done():
		l.t.Fatal("nothing read the request's body to its end")
	}
	// for a connection closed over that read to be closed; too short a
	// wait only misses a cut stream
	time.Sleep(100 * time.Millisecond)
	close(l.more)
	rest := ""
	for sc.Scan() {
		rest += sc.Text() + "\n"
	}
	if !strings.Contains(rest, "data: second") {
		l.t.Errorf("the rest of the stream: %q (%v)", rest, sc.Err())
	}
}
