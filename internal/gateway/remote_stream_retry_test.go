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

func saveRemoteStream(t *testing.T, url string) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Key: "k", Preset: provider.RemoteMagpiePreset,
		Chat: url + "/v1", Models: []string{"fake/m"}}); err != nil {
		t.Fatal(err)
	}
}

func askRemoteStream(t *testing.T, url string) (int, string) {
	t.Helper()
	saveRemoteStream(t, url)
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

// A local read error can be written as an SSE error too. Only a failure
// the remote itself reported should spend its retry budget (#12065).
func TestRemoteMagpieStreamEnd(t *testing.T) {
	for _, api := range []string{"chat", "messages"} {
		for _, header := range []string{providerHeader, "X-Should-Retry"} {
			for _, end := range []string{"cut", "empty", "error", "held"} {
				t.Run(api+"/"+header+"/"+end, func(t *testing.T) {
					fresh(t)
					var calls atomic.Int32
					remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						io.Copy(io.Discard, r.Body)
						w.Header().Set("Content-Type", "text/event-stream")
						if calls.Add(1) > 1 {
							io.WriteString(w, chatFromB)
							return
						}
						if header == providerHeader {
							w.Header().Set(header, "fake")
						} else {
							w.Header().Set(header, "false")
						}
						io.WriteString(w, ": keepalive\n")
						w.(http.Flusher).Flush()
						switch end {
						case "cut":
							conn, _, err := w.(http.Hijacker).Hijack()
							if err != nil {
								t.Error(err)
								return
							}
							conn.Close()
						case "error":
							io.WriteString(w, "\ndata: {\"error\":{\"message\":\"temporary overload\",\"type\":\"api_error\"}}\n\n")
						case "held":
							// xAI's bare refusal: the remote holds the
							// conversation and says why when asked again
							io.WriteString(w, "\ndata: {\"error\":{\"code\":\"permission-denied\",\"message\":\"This request is not permitted.\",\"type\":\"api_error\"}}\n\n")
						}
					}))
					defer remote.Close()
					var code int
					var body string
					if api == "messages" {
						saveRemoteStream(t, remote.URL)
						code, body = postMessages(t, `{"model":"office/fake/m","stream":true,"max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`)
					} else {
						code, body = askRemoteStream(t, remote.URL)
					}
					want, text := int32(2), "from b"
					if end == "error" {
						want, text = 1, "temporary overload"
					}
					if calls.Load() != want || !strings.Contains(body, text) {
						t.Fatalf("want %d calls and %q, got %d calls, HTTP %d %s", want, text, calls.Load(), code, body)
					}
				})
			}
		}
	}
}

// Both members fail before the pause. A answers in the next round, so
// the keepalive can name the route but must not promise B's answer.
func TestRemoteMagpieStreamRouteDuringPause(t *testing.T) {
	fresh(t)
	scaled(t, 2*time.Second)
	retryPause, keepHeldAfter = 100*time.Millisecond, 120*time.Millisecond
	busy := busyReply{code: 503, body: `{"error":{"message":"temporary overload","type":"server_error"}}`}
	a := &busyUpstream{replies: []busyReply{busy, {code: 200, body: strings.ReplaceAll(chatFromB, "from b", "from a")}}}
	b := &busyUpstream{replies: []busyReply{busy}}
	for id, u := range map[string]*busyUpstream{"a": a, "b": b} {
		up := httptest.NewServer(u)
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Chat: up.URL + "/v1", Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("User-Agent", "magpie/test")
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	h := rec.Result().Header
	if a.asked() != 2 || b.asked() != 1 || !strings.Contains(rec.Body.String(), ": keepalive") || !strings.Contains(rec.Body.String(), "from a") {
		t.Fatalf("want A B A across a pause, got A %d B %d: %s", a.asked(), b.asked(), rec.Body)
	}
	if h.Get(routeHeader) == "" || h.Get(providerHeader) != "" || h.Get(modelHeader) != "" || h.Get("X-Should-Retry") != "false" {
		t.Errorf("want only route and retry hint at the pause, got %v", h)
	}
}
