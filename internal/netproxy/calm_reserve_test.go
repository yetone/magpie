package netproxy

import (
	"context"
	"crypto/tls"
	"net/http"
	"sync"
	"testing"
	"time"
)

// Requests that take a kept connection while others on it end never lock
// the vendor's pool. x/net before 0.58 built with Go 1.27 did: Reserve ran
// the connection's state hook under the lock the hook takes, inside
// GetClientConn, and every later request to that host waited for good
// (golang/go#80680; #7168, #8584). Go 1.26 doesn't build that path, so
// there this passes on the old x/net too.
func TestCalmPoolTakesConnectionsWhileOthersEnd(t *testing.T) {
	srv, _ := slowH2(t, time.Millisecond)
	// Not calmTransport: its cleanup closes idle connections, which waits
	// on the same lock when it is held.
	tr := &http.Transport{ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	if err := CalmHTTP2(tr); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	done := make(chan struct{})
	errs := make(chan error, 32)
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		for range 32 {
			wg.Go(func() {
				for range 60 {
					if _, err := calmAsk(tr, ctx, srv.URL); err != nil {
						errs <- err
						return
					}
				}
			})
		}
		wg.Wait()
	}()
	select {
	case <-done:
	case <-time.After(time.Minute):
		t.Fatal("the pool is locked: requests still wait after a minute")
	}
	tr.CloseIdleConnections()
	select {
	case err := <-errs:
		t.Fatal(err)
	default:
	}
}
