package netproxy

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"
)

type freshKey struct{}

// Fresh is ctx for a request that goes out on a connection dialled for it
// alone, through a transport Dispatch made: none of the connections the
// transport keeps is used, nor kept after it. A try let go for being slow
// to start is asked again on a new connection (the gateway's FirstToken
// on the last one left, uk.jent on Discord): over HTTP/2 a cancelled
// stream leaves its connection open and pooled, and closing the idle
// connections leaves one another request is on, so the request after it
// could go out on the same stalled connection.
func Fresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, freshKey{}, true)
}

// FreshAsked says ctx's request was marked Fresh.
func FreshAsked(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	on, _ := ctx.Value(freshKey{}).(bool)
	return on
}

// freshIdle is how long the connection of a Fresh request is kept once
// its reply is read, should its body not be closed: the transport it was
// dialled by is the request's alone, and nothing else will take it.
var freshIdle = 5 * time.Second

// oneShot is a transport like t, routed r, with no connection of its
// own yet: its first request dials. A calmed transport's HTTP/2 pool is
// set up anew (as transport does for a clone), or the clone would hand
// its new connection to t's pool, for t's next requests to take.
func (d *dispatch) oneShot(t *http.Transport, r route) *http.Transport {
	f := t.Clone()
	// over HTTP/2 too: x/net closes a connection once idle when its
	// transport keeps none (closeOnIdle)
	f.DisableKeepAlives, f.IdleConnTimeout = true, freshIdle
	if pool, ok := calmed.Load(d.base); ok {
		f.TLSNextProto = nil
		if !r.h1 {
			CalmHTTP2WithPingInterval(f, pool.(*calmPool).pingInterval)
		}
	}
	return f
}

// dropAfter closes one's connection once res's body is closed, or at
// once when there is no body to read.
func dropAfter(one *http.Transport, res *http.Response, err error) (*http.Response, error) {
	if err == nil && res != nil && res.StatusCode == http.StatusSwitchingProtocols {
		// a WebSocket's: its connection is the body, taken from the pool
		calmed.Delete(one)
		return res, err
	}
	if err != nil || res == nil || res.Body == nil || res.Body == http.NoBody {
		dropOneShot(one)
		return res, err
	}
	res.Body = &oneShotBody{ReadCloser: res.Body, one: one}
	return res, nil
}

func dropOneShot(one *http.Transport) {
	one.CloseIdleConnections()
	calmed.Delete(one)
}

// oneShotBody is a Fresh request's reply: closing it drops the
// connection it came on.
type oneShotBody struct {
	io.ReadCloser
	one  *http.Transport
	once sync.Once
}

func (b *oneShotBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(func() { dropOneShot(b.one) })
	return err
}
