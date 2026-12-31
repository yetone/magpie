package gateway

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// takenNoMore are what has magpie answer another machine no more while its
// gateway key is still on.
var takenNoMore = map[string]func() error{
	"magpie isn't shared": func() error { return access.ConfigureLAN(false, false) },
	"the allow list leaves its address out": func() error {
		return settings.Edit(func(s *settings.Settings) error {
			s.AllowIPs = []string{"198.51.100.0/24"}
			return nil
		})
	},
	"a client certificate is asked for": func() error { return settings.SetMTLS(true) },
}

const farPeer = "192.168.1.9:5000"

func onlyShared(t *testing.T) {
	t.Helper()
	for _, e := range []string{"MAGPIE_ADDR", "MAGPIE_PUBLIC_URL", "MAGPIE_TRUST_PROXY", AllowIPsEnv} {
		t.Setenv(e, "")
	}
}

// What outlives its request was judged only as it opened, so another
// machine's went on after magpie stopped answering that machine: with its
// key still on, only a new request was refused.
func TestConnectionsEndWhereMagpieAnswersNoMore(t *testing.T) {
	for name, change := range takenNoMore {
		t.Run("a realtime session, "+name, func(t *testing.T) {
			u, _, ts := rtServe(t)
			onlyShared(t)
			was := realtimeKeyCheck
			realtimeKeyCheck = 20 * time.Millisecond
			t.Cleanup(func() { realtimeKeyCheck = was })
			_, secrets := newCaller(t, "Laptop")
			c, resp, err := rtDial(t, ts, "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus",
				http.Header{"X-Test-Remote": {farPeer}, "Authorization": {"Bearer " + secrets[0]}})
			if err != nil {
				t.Fatalf("open session: %v %v", err, resp)
			}
			if err := change(); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, _, err = c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
				t.Fatalf("the session is still open: %v", err)
			}
			rtClosed(t, u)
		})
		t.Run("a browser, "+name, func(t *testing.T) {
			fresh(t)
			onlyShared(t)
			was := browserKeyCheck
			t.Cleanup(func() { browserKeyCheck = was })
			s, ts := sockServer(t)
			keys, secrets := newCaller(t, "Laptop")
			browserKeyCheck = 20 * time.Millisecond
			fakeExtensionWith(t, ts.URL, secrets[0], http.Header{"X-Test-Remote": {farPeer}}, "Chrome/141",
				func(_, _, _ string, _ map[string]any) any { return map[string]any{} })
			count := func() int { return len(s.browser.all(keyedSession(keys[0].ID, "x"))) }
			for deadline := time.Now().Add(10 * time.Second); count() != 1; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the browser never connected")
				}
			}
			time.Sleep(100 * time.Millisecond) // several looks
			if count() != 1 {
				t.Fatal("the browser was let go before anything changed")
			}
			if err := change(); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(10 * time.Second); count() != 0; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the browser is still connected")
				}
			}
		})
		t.Run("the route events, "+name, func(t *testing.T) {
			fresh(t)
			onlyShared(t)
			streamCheckedEachTime(t)
			s, ts := sockServer(t)
			_, key := displayKey(t)
			req, _ := http.NewRequest(http.MethodGet, ts.URL+routeEventsPath, nil)
			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("X-Test-Remote", farPeer)
			req.Header.Set("Last-Event-ID", activitySnapshot(t, ts.URL, key).Cursor)
			res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { res.Body.Close() })
			scan := bufio.NewScanner(res.Body)
			s.trace.begin(Route{Time: time.Now(), Agent: "codex"})
			mustActivity(t, scan)
			if err := change(); err != nil {
				t.Fatal(err)
			}
			s.trace.begin(Route{Time: time.Now(), Agent: "claude"}) // wakes the stream
			if ev, ok := nextActivity(t, scan); ok {
				t.Fatalf("the stream is still told: %+v", ev)
			}
		})
	}
}

// This computer's own connections are let go by none of it, and another
// machine's go on while its address is on the list.
func TestStillTaken(t *testing.T) {
	from := func(addr string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		r.RemoteAddr, r.Host = addr, "127.0.0.1:3425"
		return r
	}
	own, far := from("127.0.0.1:5000"), from(farPeer)
	for name, change := range takenNoMore {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			onlyShared(t)
			newCaller(t, "Laptop") // shares magpie
			if err := settings.Edit(func(s *settings.Settings) error {
				s.AllowIPs = []string{"192.168.1.0/24"}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if !stillTaken(own) || !stillTaken(far) {
				t.Fatal("a connection is let go while both are answered")
			}
			if err := change(); err != nil {
				t.Fatal(err)
			}
			if !stillTaken(own) {
				t.Error("this computer's own is let go")
			}
			if stillTaken(far) {
				t.Error("another machine's goes on")
			}
		})
	}
}
