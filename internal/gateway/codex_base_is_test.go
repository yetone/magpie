package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A usage read goes on when whoever asked for it gives up. A test that put
// CodexBase back with one out had it read CodexBase meanwhile, a race
// (TestNearCapWaitsThenHolds on CI), or ask the real address.
func TestCodexBaseStaysWhileAReadIsOut(t *testing.T) {
	codexSignedIn(t)
	asked, hold, seen := make(chan struct{}, 8), make(chan struct{}), make(chan string, 8)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-hold
		seen <- provider.CodexBase
		w.WriteHeader(503)
	}))
	t.Cleanup(fake.Close)
	base := fake.URL + "/backend-api/codex"
	t.Run("leaves a read out", func(t *testing.T) {
		codexBaseIs(t, base)
		provider.StaleAllowance("codex", "me@example.com")
		ctx, giveUp := context.WithCancel(context.Background())
		gone := make(chan struct{})
		go func() { defer close(gone); provider.LoginUsage(ctx, "codex") }()
		select {
		case <-asked:
		case <-time.After(time.Minute):
			t.Error("the account's usage was never asked for")
		}
		giveUp()
		<-gone
		// the vendor answers after this test's end has begun
		time.AfterFunc(300*time.Millisecond, func() { close(hold) })
	})
	select {
	case got := <-seen:
		if got != base {
			t.Errorf("CodexBase was put back to %s with a read still out", got)
		}
	case <-time.After(time.Minute):
		t.Error("the read never ended")
	}
}
