package gateway

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Conan on Discord: six ChatGPT Team accounts, "In order", each shown
// "paused · 502 failed" beside `ChatGPT: Post
// "https://chatgpt.com/backend-api/codex/responses": EOF`, the usage
// reads timing out on the same network. One conversation went from
// account to account, each one rested in turn for the network's doing.
// Now an account's request that got no reply is asked again of the same
// account, nobody rests, and the subscription's other accounts, which go
// the same way, aren't sent it.
func TestUnreachedAccountRestsNotNorHops(t *testing.T) {
	pause := retryPause
	retryPause = time.Millisecond
	t.Cleanup(func() { retryPause = pause })
	fresh(t)
	home := os.Getenv("HOME")
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	auth := func(email, acct string) map[string]any {
		return map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
			"id_token": claims(map[string]any{"email": email,
				"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "team"}}),
			"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "who": acct}),
			"refresh_token": "r-" + acct, "account_id": acct}}
	}
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "auth.json"), mustJSON(auth("a@example.com", "acct-a")), 0o600)
	os.MkdirAll(filepath.Dir(provider.Path()), 0o755)
	os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "logins.json"), mustJSON([]map[string]any{
		{"agent": "codex", "user": "b@example.com", "plan": "team", "on": true, "seen": time.Now(), "auth": auth("b@example.com", "acct-b")},
		{"agent": "codex", "user": "c@example.com", "plan": "team", "on": true, "seen": time.Now(), "auth": auth("c@example.com", "acct-c")},
	}), 0o600)

	var drop atomic.Int32 // posts to close unanswered, from now on
	var mu sync.Mutex
	var posts []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// a fresh connection each time: one kept alive and closed is
		// sent again by the transport itself (replayable), unseen here
		w.Header().Set("Connection", "close")
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write(mustJSON(map[string]any{"models": []map[string]any{{"slug": "gpt-6.2-astra", "display_name": "GPT-6.2-Astra",
				"visibility": "list", "priority": 1, "supported_reasoning_levels": []map[string]any{{"effort": "medium"}},
				"default_reasoning_level": "medium", "context_window": 272000, "supported_in_api": true}}}))
			return
		}
		io.ReadAll(r.Body)
		mu.Lock()
		posts = append(posts, r.Header.Get("chatgpt-account-id"))
		mu.Unlock()
		if drop.Add(-1) >= 0 {
			if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
				c.Close()
			}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-6.2-astra"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong"}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	old := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = old })

	s := New()
	turn := func() (int, string, []string) {
		t.Helper()
		mu.Lock()
		posts = nil
		mu.Unlock()
		body := `{"model":"codex/gpt-6.2-astra","instructions":"You are Codex.","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"ping"}]}],"tools":[],"tool_choice":"auto","parallel_tool_calls":true,"reasoning":{"effort":"medium","summary":"auto"},"store":false,"stream":true,"prompt_cache_key":"019ac9c4-conan"}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+TokenFor("codex"))
		req.Header.Set("Content-Type", "application/json")
		s.Handler().ServeHTTP(rec, req)
		mu.Lock()
		defer mu.Unlock()
		return rec.Code, rec.Body.String(), append([]string(nil), posts...)
	}
	resting := func() []string {
		var out []string
		for k := range rests() {
			if strings.HasPrefix(k, "codex") {
				out = append(out, k)
			}
		}
		return out
	}
	// ChatGPT answers: the network was up a moment ago
	drop.Store(0)
	code, out, got := turn()
	if code != 200 {
		t.Fatalf("first turn: %d %s", code, out)
	}
	first := got[0]

	t.Run("no reply once", func(t *testing.T) {
		drop.Store(1)
		code, out, got := turn()
		if code != 200 || !strings.Contains(out, "pong") {
			t.Fatalf("%d after posts %v: %.300s", code, got, out)
		}
		if len(got) != 2 || got[0] != first || got[1] != first {
			t.Fatalf("posts %v; want %s asked again, no other account", got, first)
		}
		if r := resting(); len(r) != 0 {
			t.Fatalf("resting %v", r)
		}
		tries := lastRoute(s).Tries
		if tries[0].Fail != failUnreached || tries[0].Rest != nil && tries[0].Rest.Until.After(time.Now()) {
			t.Fatalf("the first try %+v", tries[0])
		}
	})

	t.Run("no reply at all", func(t *testing.T) {
		for round := range 2 {
			drop.Store(1000)
			code, out, got := turn()
			if code != http.StatusBadGateway || !strings.Contains(out, "EOF") {
				t.Fatalf("round %d: %d after posts %v: %.300s", round, code, got, out)
			}
			if len(got) != 1+lastRetries {
				t.Fatalf("round %d: posts %v; want %s asked %d times", round, got, first, 1+lastRetries)
			}
			for _, a := range got {
				if a != first {
					t.Fatalf("round %d: posts %v; the other accounts, the same way to chatgpt.com, were sent it", round, got)
				}
			}
			if r := resting(); len(r) != 0 {
				t.Fatalf("round %d: resting %v", round, r)
			}
			for _, try := range lastRoute(s).Tries {
				if try.Fail != failUnreached || try.Rest != nil && try.Rest.Until.After(time.Now()) {
					t.Fatalf("round %d: a try %+v", round, try)
				}
			}
		}
		// and the network back, the conversation's account answers
		drop.Store(0)
		code, out, got := turn()
		if code != 200 || len(got) != 1 || got[0] != first {
			t.Fatalf("after: %d posts %v: %.300s", code, got, out)
		}
	})
}

// noReply reads magpie's 502 for a request whose connection failed, in Go's
// words and Bun's, plain and in JSON; a reply that came, slow or not, is
// not one.
func TestNoReply(t *testing.T) {
	for _, body := range []string{
		`ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": EOF`,
		`{"error":{"message":"ChatGPT: Post \"https://chatgpt.com/backend-api/codex/responses\": EOF","type":"api_error"}}`,
		`{"type":"error","error":{"type":"api_error","message":"ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": EOF"}}`,
		`ChatGPT: Get "https://chatgpt.com/backend-api/wham/usage": net/http: TLS handshake timeout`,
		`ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": unexpected EOF`,
		`ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": read tcp 192.168.1.5:52144->104.18.32.47:443: read: connection reset by peer`,
		`ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": read tcp 192.168.1.5:52144->104.18.32.47:443: wsarecv: An existing connection was forcibly closed by the remote host.`,
		`ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": dial tcp: lookup chatgpt.com: no such host`,
		`ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": dial tcp 104.18.32.47:443: i/o timeout`,
		`ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": http2: client connection lost`,
		// a plugin's fetch, in Bun's words
		`Kiro: Post "https://q.us-east-1.amazonaws.com/generateAssistantResponse": Unable to connect. Is the computer able to access the url?`,
		`Kiro: Post "https://q.us-east-1.amazonaws.com/generateAssistantResponse": The socket connection was closed unexpectedly. For more information, pass ` + "`verbose: true`" + ` in the second argument to fetch()`,
	} {
		if !noReply(http.StatusBadGateway, []byte(body)) {
			t.Errorf("not read as no reply: %s", body)
		}
	}
	for _, c := range []struct {
		status int
		body   string
	}{
		// a reply slow to come: the vendor was reached
		{502, `ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": net/http: timeout awaiting response headers`},
		{502, `ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": context deadline exceeded`},
		// the vendor's own 502, and another status
		{502, `{"error":{"message":"upstream connect error or disconnect/reset before headers. reset reason: connection termination"}}`},
		{502, `{"error":{"message":"Bad gateway"}}`},
		{500, `ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": EOF`},
		{503, `ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": EOF`},
		// a model that wrote the words in its answer is no URL magpie dialled
		{502, `the error was EOF`},
	} {
		if noReply(c.status, []byte(c.body)) {
			t.Errorf("read as no reply: %d %s", c.status, c.body)
		}
	}
}

// Only a subscription account's no reply is the way's, not the account's:
// a key's provider (a relay whose host took no connection) rests as it
// did, and a proxy that took no connection is still read as the proxy's.
func TestUnreachedIsAnAccounts(t *testing.T) {
	fresh(t)
	eof := []byte(`ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": EOF`)
	acct := candidate{p: provider.Provider{ID: "codex", Name: "ChatGPT", Account: &provider.Account{User: "a@example.com"}}, model: "gpt-6.2-astra"}
	key := candidate{p: provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.example/v1"}, model: "gpt-6.2-astra"}
	if f := failureOf(&acct, 502, eof); f != failUnreached {
		t.Fatalf("an account's EOF read as %q", f)
	}
	relay := []byte(`Relay: do request failed: Post "https://api.openai.com/v1/responses": EOF`)
	if f := failureOf(&key, 502, relay); f == failUnreached {
		t.Fatalf("a key's EOF read as %q", f)
	}
	if f := failureOf(&acct, 502, []byte(`ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": proxyconnect tcp: dial tcp 127.0.0.1:7890: connect: connection refused`)); f != failProxy {
		t.Fatalf("a proxy down read as %q", f)
	}
	s := New()
	s.network.heardNet()
	if r := s.restAfterMarked(acct, 502, http.Header{}, eof, false); r.By != "off" || r.Until.After(time.Now()) || r.Why != failUnreached {
		t.Fatalf("an account rests for no reply: %+v", r)
	}
	if r := s.restAfterMarked(key, 502, http.Header{}, relay, false); r.Why == failUnreached || !r.Until.After(time.Now()) {
		t.Fatalf("a key's provider doesn't rest for its host taking no connection: %+v", r)
	}
}

// The accounts left out after no reply are the ones that go the same way:
// the same provider through the same proxy. An account with its own proxy,
// another provider's account and a key are still asked.
func TestOffRoute(t *testing.T) {
	fresh(t)
	acct := func(id, user string, own map[string]string) candidate {
		return candidate{p: provider.Provider{ID: id, Account: &provider.Account{User: user}, AccountProxies: own}, model: "m"}
	}
	proxies := map[string]string{"c@example.com": "socks5://127.0.0.1:1080"}
	a := acct("codex", "a@example.com", proxies)
	left := []candidate{
		acct("codex", "b@example.com", proxies),
		acct("codex", "c@example.com", proxies),
		acct("claude", "a@example.com", nil),
		{p: provider.Provider{ID: "codex", Key: "k"}, model: "m"},
	}
	var got []string
	for _, c := range offRoute(left, wayOf(&a)) {
		got = append(got, c.p.ID+":"+c.who())
	}
	if len(got) != 3 || strings.Contains(strings.Join(got, ","), "b@example.com") {
		t.Fatalf("left %v; want all but b", got)
	}
	w := []Weighed{{}, {}, {}, {}}
	kept, keptW := offRouteWeighed(left, w, wayOf(&a))
	if len(kept) != 3 || len(keptW) != 3 {
		t.Fatalf("weighed: %d candidates, %d weights", len(kept), len(keptW))
	}
}
