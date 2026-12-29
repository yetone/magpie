package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// What a request says of its client is said for the owner's accounts only
// when the request is the owner's. Someone given a key held to one model
// could name a Codex that doesn't exist once, and every request of the
// owner's ChatGPT accounts said it was that Codex until magpie restarted.
// And a version is one of a release's shape, whoever says it.
func TestCodexVersionOfAGivenKeyIsNotTheOwners(t *testing.T) {
	ask := func(t *testing.T, s *Server, key, ua, ver string) {
		t.Helper()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-6.1-sol","stream":true,"input":"ping"}`))
		if key == "" {
			req.Header.Set("Authorization", "Bearer chatgpt-token")
			req.Header.Set("chatgpt-account-id", "acct-1")
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		req.Header.Set("originator", strings.SplitN(ua, "/", 2)[0])
		req.Header.Set("User-Agent", ua)
		req.Header.Set("version", ver)
		s.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}
	const (
		cli = "codex_cli_rs/"
		mac = " (Mac OS 26.6.0; arm64) ghostty/1.2.0"
		own = "0.150.0" // the owner's, older than the one magpie knows
	)
	for _, c := range []struct {
		name    string
		held    bool // by a key held to a model
		keyed   bool // by a key held to nothing
		ua, ver string
		learned bool
	}{
		{name: "a held key's version", held: true, ua: cli + "999.0.0" + mac, ver: "999.0.0"},
		{name: "a held key's app", held: true, ua: "Codex Desktop/999.0.0 (Mac OS 26.6.0; arm64) unknown (Codex Desktop; 99.9999.99999)", ver: "999.0.0"},
		{name: "a version of many digits", ua: cli + own + mac, ver: strings.Repeat("9", 5000) + ".0.0"},
		{name: "the owner's newer Codex", ua: cli + "0.199.0" + mac, ver: "0.199.0", learned: true},
		{name: "the owner's on a key", keyed: true, ua: cli + "0.199.0" + mac, ver: "0.199.0", learned: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			codexSignedIn(t, "spare@example.com")
			provider.ForgetCodexClientsForTest()
			t.Cleanup(provider.ForgetCodexClientsForTest)
			var mu sync.Mutex
			var said []string
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				if strings.HasSuffix(r.URL.Path, "/responses") {
					mu.Lock()
					said = append(said, r.Header.Get("version"))
					mu.Unlock()
				}
				io.WriteString(w, sse(
					`data: {"type":"response.created","response":{"id":"r1","model":"gpt-6.1-sol"}}`,
					`data: {"type":"response.output_text.delta","delta":"pong"}`,
					`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
			}))
			t.Cleanup(up.Close)
			was := provider.CodexBase
			provider.CodexBase = up.URL + "/backend-api/codex"
			t.Cleanup(func() { provider.CodexBase = was })

			s := New()
			ask(t, s, "", cli+own+mac, own)
			if len(said) != 1 {
				t.Fatalf("the owner's turn reached the account %d times", len(said))
			}
			before := said[0]
			key := ""
			if c.held || c.keyed {
				keys, secrets := newCaller(t, "Given")
				if c.held {
					if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"relay/m"}}); err != nil {
						t.Fatal(err)
					}
				}
				key = secrets[0]
			}
			ask(t, s, key, c.ua, c.ver)
			said = nil
			ask(t, s, "", cli+own+mac, own)
			if len(said) != 1 {
				t.Fatalf("the owner's turn reached the account %d times", len(said))
			}
			want := before
			if c.learned {
				want = c.ver
			}
			if said[0] != want {
				t.Errorf("the owner's turn says it is Codex %.40s (%d characters), want %s", said[0], len(said[0]), want)
			}
			if _, err := os.Stat(filepath.Join(settings.Dir(), "codex-app.json")); err == nil {
				t.Error("the app a held key's request named is kept as the owner's")
			}
		})
	}
}

// The headers a test of a relay goes out with are the owner's own client's:
// those on a key given to someone else are kept only until the owner's come.
func TestClientOfAGivenKeyDoesNotTakeTheOwners(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var asked []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		asked = append(asked, r.Header.Get("User-Agent"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"pong"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":1}}`)
	}))
	t.Cleanup(up.Close)
	p := provider.Provider{ID: "relay", Name: "Relay", Anthropic: up.URL, Key: "k", Models: []string{"m"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Given", "Mine")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"relay/m"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	ask := func(key, ua string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"relay/m","max_tokens":20,"messages":[{"role":"user","content":"ping"}]}`))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("User-Agent", ua)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", ua, w.Code, w.Body.String())
		}
	}
	tested := func() string {
		t.Helper()
		asked = nil
		if rs := p.TestModels(provider.TestAs(t.Context(), provider.ClientClaudeCode), []string{"m"}); len(rs) != 1 || !rs[0].OK {
			t.Fatalf("the test: %+v", rs)
		}
		return strings.Join(asked, ", ")
	}
	const given, mine = "claude-cli/2.1.1 (external, cli)", "claude-cli/2.1.300 (external, cli)"
	ask(secrets[0], given)
	if got := tested(); got != given {
		t.Errorf("with only the given key's client seen, a test goes as %q, want %q", got, given)
	}
	ask(secrets[1], mine)
	ask(secrets[0], given)
	if got := tested(); got != mine {
		t.Errorf("a test goes as %q, want the owner's %q", got, mine)
	}
}
