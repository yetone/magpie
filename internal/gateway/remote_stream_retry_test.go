package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A real remote can commit 200 during a patience pause before it has a
// final answer. Only the remote should repeat the vendor call (#12065).
func TestRemoteMagpieStreamAfterPause(t *testing.T) {
	fresh(t)
	scaled(t, 500*time.Millisecond)
	u := &busyUpstream{replies: []busyReply{{code: 503, body: `{"error":{"type":"server_error","message":"temporary overload"}}`}}}
	vendor := httptest.NewServer(u)
	defer vendor.Close()
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: vendor.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	h := New().Handler()
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		h.ServeHTTP(w, r)
	}))
	defer remote.Close()
	code, body := askRemoteStream(t, remote.URL)
	if code != 200 || !strings.Contains(body, "temporary overload") || u.asked() < 2 {
		t.Fatalf("want streamed error after remote retries, got %d, %d attempts, %s", code, u.asked(), body)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("one request reached the remote %d times (%d vendor attempts), want one remote call", n, u.asked())
	}
}

func askRemoteStream(t *testing.T, url string) (int, string) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Key: "k", Preset: provider.RemoteMagpiePreset,
		Chat: url + "/v1", Models: []string{"fake/m"}}); err != nil {
		t.Fatal(err)
	}
	return postAs(t, New(), "", `{"model":"office/fake/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
}

func TestRemoteMagpieStreamBeforeRouting(t *testing.T) {
	fresh(t)
	var calls atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			io.WriteString(w, ": keepalive\n\ndata: {\"error\":{\"message\":\"temporary overload\",\"type\":\"api_error\"}}\n\n")
			return
		}
		io.WriteString(w, chatFromB)
	}))
	defer remote.Close()
	if code, body := askRemoteStream(t, remote.URL); code != 200 || !strings.Contains(body, "from b") || calls.Load() != 2 {
		t.Fatalf("want recovery on second ask, got %d calls, %d %s", calls.Load(), code, body)
	}
}

// The first remote already routed the request. The other member can
// still recover on its second try, without asking the remote again.
func TestRemoteMagpieStreamFallback(t *testing.T) {
	fresh(t)
	var calls atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set(providerHeader, "fake")
		io.WriteString(w, ": keepalive\n\ndata: {\"error\":{\"message\":\"temporary overload\",\"type\":\"api_error\"}}\n\n")
	}))
	defer remote.Close()
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Key: "k", Preset: provider.RemoteMagpiePreset,
		Chat: remote.URL + "/v1", Models: []string{"fake/m"}}); err != nil {
		t.Fatal(err)
	}
	b := &busyUpstream{replies: []busyReply{
		{code: 503, body: `{"error":{"message":"temporary overload"}}`},
		{code: 200, body: chatFromB},
	}}
	up := httptest.NewServer(b)
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "b", Name: "B", Key: "k", Chat: up.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"office/fake/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	code, body := postAs(t, New(), "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from b") || calls.Load() != 1 || b.asked() != 2 {
		t.Fatalf("want remote once, B twice, got %d, %d, %d %s", calls.Load(), b.asked(), code, body)
	}
}
