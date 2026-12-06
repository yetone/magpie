package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func clearCodexJars(t *testing.T) {
	t.Helper()
	clean := func() {
		codexJars.Lock()
		clear(codexJars.byAcct)
		codexJars.Unlock()
	}
	clean()
	t.Cleanup(clean)
}

// PaulT on Discord: Codex's turns at Ultrafast through magpie answered 529
// server_is_overloaded over and over, while the same two Pro accounts in
// Codex never did. Codex keeps the cookies the ChatGPT backend's front sets
// (__oailb and __cflb pin it to a load balancer and backend) and sends them
// back on its next requests; magpie sent none. Now each account's requests
// carry the ones that account's replies set, and only the names Codex keeps.
func TestCodexAccountSendsItsLoadBalancerCookies(t *testing.T) {
	for _, tc := range []struct {
		name   string
		spares []string
	}{
		// Codex's own sign-in the only account: relayed (codexUpstreamOn)
		{"relayed", nil},
		// beside a spare: the pool's own send (forwardOnce)
		{"pool", []string{"spare@example.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			codexSignedIn(t, tc.spares...)
			clearCodexJars(t)
			var mu sync.Mutex
			var heads []http.Header
			refuse1 := false
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.ReadAll(r.Body)
				acct := r.Header.Get("chatgpt-account-id")
				mu.Lock()
				heads = append(heads, r.Header.Clone())
				n, no := len(heads), refuse1 && acct == "acct-1"
				mu.Unlock()
				http.SetCookie(w, &http.Cookie{Name: "__oailb", Value: "lb-" + acct + "-" + strconv.Itoa(n), Path: "/"})
				http.SetCookie(w, &http.Cookie{Name: "__cflb", Value: "cf-" + acct, Path: "/", MaxAge: 3600})
				http.SetCookie(w, &http.Cookie{Name: "cf_chl_rc_i", Value: "chl-" + acct, Path: "/"})
				// not one Codex keeps
				http.SetCookie(w, &http.Cookie{Name: "__Secure-next-auth.session-token", Value: "secret", Path: "/"})
				if no {
					w.WriteHeader(429)
					io.WriteString(w, `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","resets_in_seconds":7200}}`)
					return
				}
				io.WriteString(w, sse(
					`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
					`data: {"type":"response.output_text.delta","delta":"pong"}`,
					`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
			}))
			t.Cleanup(up.Close)
			was := provider.CodexBase
			provider.CodexBase = up.URL + "/backend-api/codex"
			t.Cleanup(func() { provider.CodexBase = was })

			s := New()
			ask := func() []http.Header {
				t.Helper()
				mu.Lock()
				n := len(heads)
				mu.Unlock()
				rec := httptest.NewRecorder()
				req := httptest.NewRequest("POST", CodexPath+"/responses",
					strings.NewReader(`{"model":"gpt-5.5","stream":true,"input":"ping"}`))
				req.Header.Set("Authorization", "Bearer chatgpt-token")
				req.Header.Set("chatgpt-account-id", "acct-1")
				req.Header.Set("User-Agent", "codex_cli_rs/0.173.0")
				s.Handler().ServeHTTP(rec, req)
				if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
					t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
				}
				mu.Lock()
				defer mu.Unlock()
				return slices.Clone(heads[n:])
			}
			cookies := func(h http.Header) string {
				return strings.Join(h.Values("Cookie"), "; ")
			}

			first := ask()
			if len(first) != 1 || cookies(first[0]) != "" {
				t.Fatalf("first request: %v", first)
			}
			got := ask()
			if len(got) != 1 {
				t.Fatalf("second request: %v", got)
			}
			c := cookies(got[0])
			for _, want := range []string{"__oailb=lb-acct-1-1", "__cflb=cf-acct-1", "cf_chl_rc_i=chl-acct-1"} {
				if !strings.Contains(c, want) {
					t.Errorf("second request's cookies %q, want %s", c, want)
				}
			}
			if strings.Contains(c, "secret") {
				t.Errorf("a cookie Codex doesn't keep went back: %q", c)
			}
			// the backend's newer pin replaces the older
			if c := cookies(ask()[0]); !strings.Contains(c, "__oailb=lb-acct-1-2") || strings.Contains(c, "lb-acct-1-1") {
				t.Errorf("third request's cookies %q, want the second reply's pin", c)
			}
			if tc.spares == nil {
				return
			}
			// acct-1 out: acct-2 is asked without acct-1's cookies
			mu.Lock()
			refuse1 = true
			mu.Unlock()
			got = ask()
			if len(got) != 2 || got[1].Get("chatgpt-account-id") != "acct-2" {
				t.Fatalf("moved: %v", got)
			}
			if c := cookies(got[1]); c != "" {
				t.Errorf("acct-2 was sent acct-1's cookies: %q", c)
			}
		})
	}
}

// Over the backend's WebSocket the cookies go in the handshake, and a
// kept socket's later turn doesn't say its handshake's again over what a
// newer reply set.
func TestCodexSocketHandshakeSendsTheAccountsCookies(t *testing.T) {
	codexSignedIn(t)
	clearCodexJars(t)
	socketOn(t)
	f := &fakeSocketBackend{keep: true}
	f.frames = keptReply(f)
	var mu sync.Mutex
	opened := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			mu.Lock()
			opened++
			n := opened
			mu.Unlock()
			http.SetCookie(w, &http.Cookie{Name: "__oailb", Value: "sock-" + strconv.Itoa(n), Path: "/"})
		}
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })

	keptPost(t, "acct-1", keptTurn("conv-1", "gpt-5.5", userPing))
	keptPost(t, "acct-1", keptTurn("conv-2", "gpt-5.5", userPing))
	// conv-1's next turn on its kept socket
	keptPost(t, "acct-1", keptTurn("conv-1", "gpt-5.5", userPing, asstPong, userAgain))
	keptPost(t, "acct-1", keptTurn("conv-3", "gpt-5.5", userPing))

	if posts, turns := f.counts(); posts != 0 || turns != 4 || f.opened() != 3 {
		t.Fatalf("%d posts, %d turns on %d sockets; want 4 turns on 3", posts, turns, f.opened())
	}
	if c := f.turn(0).header.Get("Cookie"); c != "" {
		t.Errorf("first handshake's cookies %q", c)
	}
	if c := f.turn(1).header.Get("Cookie"); c != "__oailb=sock-1" {
		t.Errorf("second handshake's cookies %q, want the first's pin", c)
	}
	if f.turn(2).socket != 1 {
		t.Fatalf("conv-1's second turn on socket %d, want the kept one", f.turn(2).socket)
	}
	if c := f.turn(3).header.Get("Cookie"); c != "__oailb=sock-2" {
		t.Errorf("third handshake's cookies %q, want the newest pin (sock-2)", c)
	}
}
