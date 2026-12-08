package gateway

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/access"
)

type realtimeKeyCheckWriter struct {
	http.ResponseWriter
}

func (w realtimeKeyCheckWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	// Change the next session's interval during this session's upgrade,
	// before its key-check goroutine can start
	realtimeKeyCheck = time.Hour
	return w.ResponseWriter.(http.Hijacker).Hijack()
}

func TestRealtimeKeyCheckCapturedBeforeUpgrade(t *testing.T) {
	was := realtimeKeyCheck
	realtimeKeyCheck = 20 * time.Millisecond
	t.Cleanup(func() { realtimeKeyCheck = was })
	u, _, ts := rtServe(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	keys, secrets := newCaller(t, "Revoked")
	front := ts.Config.Handler
	upgrade := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		front.ServeHTTP(realtimeKeyCheckWriter{w}, r)
	}))
	t.Cleanup(upgrade.Close)
	h := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}}
	c, resp, err := rtDial(t, upgrade, "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus", h)
	if err != nil {
		t.Fatalf("open session: %v %v", err, resp)
	}
	if _, err := access.Update("off-key", access.Change{Key: keys[0].ID}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err = c.Read(ctx)
	if st := websocket.CloseStatus(err); st != websocket.StatusPolicyViolation {
		t.Fatalf("revoked key's session used the interval changed during its upgrade: %v (%d)", err, st)
	}
	rtClosed(t, u)
}
