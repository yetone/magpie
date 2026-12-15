package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// reconnectHub is a hub that records the servers it was asked to reconnect.
type reconnectHub struct {
	fakeHub
	mu    sync.Mutex
	asked []string
	err   error
}

func (h *reconnectHub) Reconnect(_ context.Context, server string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, server)
	return h.err
}

func (h *reconnectHub) names() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.asked...)
}

// A magpie window beside `magpie serve` has the serving magpie reconnect
// a server, where the router's connections are (zhao_jiaxi_3261 on X).
// Only a program on this computer asks: a reconnect ends the server's
// calls under way.
func TestMCPReconnectAskedFromThisComputerAlone(t *testing.T) {
	fresh(t)
	hub := &reconnectHub{}
	withHub(t, hub)
	h := New().Handler()
	ask := func(edit func(r *http.Request)) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", MCPReconnectPath, strings.NewReader(`{"name":"fake"}`))
		r.RemoteAddr, r.Host = "127.0.0.1:50123", "127.0.0.1:3425"
		if edit != nil {
			edit(r)
		}
		h.ServeHTTP(w, r)
		return w
	}
	if w := ask(nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"reconnected":true`) {
		t.Fatalf("a program here: %d %s", w.Code, w.Body)
	}
	if got := hub.names(); len(got) != 1 || got[0] != "fake" {
		t.Fatalf("reconnected %v", got)
	}
	for name, edit := range map[string]func(r *http.Request){
		"another machine": func(r *http.Request) { r.RemoteAddr = "192.168.0.9:50123" },
		"a proxy here":    func(r *http.Request) { r.Header.Set("X-Forwarded-For", "203.0.113.7") },
		"a web page":      func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:3425") },
		"a null origin":   func(r *http.Request) { r.Header.Set("Origin", "null") },
		"a browser":       func(r *http.Request) { r.Header.Set("User-Agent", "Mozilla/5.0") },
		"a rebound name":  func(r *http.Request) { r.Host = "evil.example:3425" },
	} {
		if w := ask(edit); w.Code != http.StatusForbidden {
			t.Errorf("%s reconnected a server: %d %s", name, w.Code, w.Body)
		}
	}
	if got := hub.names(); len(got) != 1 {
		t.Fatalf("a refused ask reconnected: %v", got)
	}
}

// OwnerReconnect reaches the magpie serving the gateway's address, gives
// back why the server's tools couldn't be listed there, and says why when
// it can't ask.
func TestOwnerReconnectReachesTheServingMagpie(t *testing.T) {
	fresh(t)
	hub := &reconnectHub{}
	withHub(t, hub)
	srv := httptest.NewServer(New().Handler())
	defer srv.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(srv.URL, "http://"))
	if err := OwnerReconnect(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	if got := hub.names(); len(got) != 1 || got[0] != "fake" {
		t.Fatalf("reconnected %v", got)
	}
	hub.mu.Lock()
	hub.err = errors.New("fake exited (5)")
	hub.mu.Unlock()
	if err := OwnerReconnect(context.Background(), "fake"); err == nil || !strings.Contains(err.Error(), "exited (5)") {
		t.Fatalf("the server's failure: %v", err)
	}

	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(old.URL, "http://"))
	if err := OwnerReconnect(context.Background(), "fake"); err == nil || !strings.Contains(err.Error(), "older version") {
		t.Fatalf("an older magpie: %v", err)
	}
	t.Setenv("MAGPIE_ADDR", "192.168.0.9:3425")
	if err := OwnerReconnect(context.Background(), "fake"); err == nil || !strings.Contains(err.Error(), "not on this computer's loopback") {
		t.Fatalf("another host: %v", err)
	}
}

// While a key is asked of this computer's apps too, the reconnect asked of
// the serving magpie carries it, as every other ask of magpie's own does
// (mrchi110108 on X, #10253): without it the serving magpie answered 401.
func TestOwnerReconnectCarriesTheKeyHere(t *testing.T) {
	fresh(t)
	hub := &reconnectHub{}
	withHub(t, hub)
	// Front, as the gateway serves: lanGuard asks the key
	srv := httptest.NewServer(New().Front())
	defer srv.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(srv.URL, "http://"))
	setKeyHere(t, true)
	if err := OwnerReconnect(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	if got := hub.names(); len(got) != 1 || got[0] != "fake" {
		t.Fatalf("reconnected %v", got)
	}
}
