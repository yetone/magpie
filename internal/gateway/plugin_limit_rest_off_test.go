package gateway

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// A user on X: SenseNova, through its plugin, answers 429 for a moment
// that isn't a real limit, and the account rested for it held the next
// requests back, where asking again would have been answered. The
// editor's "Set it aside when out of quota or rate limited" was offered
// for a provider of the user's alone. Unticked on a plugin's provider,
// saved as the editor saves it, a 429 from the plugin goes to the agent
// as it came, none of its accounts is set aside, and the next request
// asks each again; ticked (the default), the same 429 rests the account
// another one stands behind, as ever.
func TestPluginLimitRestOffKeepsAsking(t *testing.T) {
	var failing atomic.Int32
	var mu sync.Mutex
	asked := map[string]int{} // the key the plugin sent → times asked
	failing.Store(1)
	pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		asked[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]++
		mu.Unlock()
		if failing.Load() == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":{"message":"Too many requests, please try again later","type":"rate_limit_error"}}`)
			return
		}
		// a plugin's account is asked for a stream
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"hi"},"finish_reason":null}]}`+"\n\n")
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	// a second account: the first one's 429 has another behind it, where
	// a rest is set by default
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := plugin.APIKey(ctx, "fakeco", 0, nil, "k2", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	set := func(off bool) {
		t.Helper()
		p, err := provider.Find(pid)
		if err != nil {
			t.Fatal(err)
		}
		if !p.TakesLimitRestOff() {
			t.Fatalf("%s isn't offered the switch", pid)
		}
		q := *p
		q.LimitRestOff = off
		if err := provider.Save(q); err != nil {
			t.Fatal(err)
		}
		if p, _ := provider.Find(pid); p == nil || !p.IsPlugin() || p.LimitRestOff != off {
			t.Fatalf("saved %v, read back %+v", off, p)
		}
	}
	rests := func() int {
		restingUntil.Lock()
		defer restingUntil.Unlock()
		return len(restingUntil.m)
	}
	took := func() map[string]int {
		mu.Lock()
		defer mu.Unlock()
		n := asked
		asked = map[string]int{}
		return n
	}
	s := New()
	req := `{"model":"` + pid + `/fake-1","messages":[{"role":"user","content":"hi"}]}`

	set(true)
	code, body := sendTo(s, "/v1/chat/completions", req)
	if code != http.StatusTooManyRequests || !strings.Contains(body, "Too many requests") {
		t.Fatalf("first, switch off: %d %s", code, body)
	}
	if n := rests(); n != 0 {
		t.Fatalf("switch off: %d rests set after the 429, want none", n)
	}
	if n := took(); n["k1"] == 0 || n["k2"] == 0 {
		t.Fatalf("switch off: both accounts asked first time round, got %v", n)
	}
	code, body = sendTo(s, "/v1/chat/completions", req)
	if code != http.StatusTooManyRequests || strings.Contains(body, "not asked again") {
		t.Fatalf("second, still 429: %d %s", code, body)
	}
	if n := took(); n["k1"] == 0 || n["k2"] == 0 {
		t.Fatalf("switch off: an account was held back after a 429: asked %v", n)
	}
	failing.Store(0)
	code, body = sendTo(s, "/v1/chat/completions", req)
	if code != http.StatusOK || !strings.Contains(body, `"hi"`) {
		t.Fatalf("third, the vendor back: %d %s", code, body)
	}

	// the default: the same 429 rests the account another stands behind
	set(false)
	noRests()
	took()
	failing.Store(1)
	code, body = sendTo(s, "/v1/chat/completions", req)
	if code != http.StatusTooManyRequests {
		t.Fatalf("switch on: %d %s", code, body)
	}
	if n := rests(); n == 0 {
		t.Fatal("switch on (the default): the 429 rested nothing")
	}
}
