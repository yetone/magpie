package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// codexKinds are the turns Codex 0.180 sends, with the ids it names each
// by (codex-rs core/src/client.rs build_session_headers, and
// prompt_cache_key's own policy): only the chat's own has its session, its
// thread and its key all the same.
var codexKinds = []struct{ name, subagent, thread, key string }{
	{"the chat itself", "", "th-parent", "th-parent"},
	{"spawned agent", "collab_spawn", "th-child", "th-parent"},
	{"its compaction", "compact", "th-child", "th-parent"},
	{"review", "review", "th-review", "th-parent"},
	{"guardian", "guardian", "th-guardian", "guardian:th-parent"},
}

// codexKindHeaders are the headers of such a turn.
func codexKindHeaders(subagent, thread string) http.Header {
	h := http.Header{}
	for k, v := range map[string]string{
		"Authorization": "Bearer chatgpt-token", "chatgpt-account-id": "acct-1", "originator": "codex_cli_rs",
		"User-Agent": "codex_cli_rs/0.180.0 (Mac OS 26.2.0; arm64) Apple_Terminal/455",
		"session-id": "th-parent", "thread-id": thread, "x-client-request-id": thread, "x-codex-window-id": thread + ":0",
	} {
		h.Set(k, v)
	}
	if subagent != "" {
		h.Set("x-openai-subagent", subagent)
		h.Set("x-codex-parent-thread-id", "th-parent")
	}
	return h
}

// codexKindBody is its body.
func codexKindBody(model, thread, key string) string {
	return `{"model":"` + model + `","stream":true,"store":false,"prompt_cache_key":"` + key + `",` +
		`"client_metadata":{"x-codex-installation-id":"11111111-2222-3333-4444-555555555555","session_id":"th-parent","thread_id":"` + thread + `"},` +
		`"input":[` + userHi + `]}`
}

// idsHeard is the account and the ids each request named, a socket's
// handshake too.
type idsHeard struct {
	mu   sync.Mutex
	asks []string
}

func (h *idsHeard) got() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.asks, ", ")
}

// idsBackend is a ChatGPT backend on which acct-2 is out of its allowance
// and every other account answers, over HTTP and over its socket.
func idsBackend(t *testing.T) *idsHeard {
	t.Helper()
	heard := &idsHeard{}
	const spent = `{"type":"usage_limit_reached","message":"The usage limit has been reached","plan_type":"plus","resets_in_seconds":7200}`
	f := &fakeSocketBackend{whole: true, keep: true, frames: func(turn socketTurn) []string {
		if turn.header.Get("chatgpt-account-id") == "acct-2" {
			return []string{`{"type":"error","status":429,"error":` + spent + `}`}
		}
		return wholeReply(turn)
	}}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/responses") {
			http.NotFound(w, r)
			return
		}
		acct, over := r.Header.Get("chatgpt-account-id"), "POST"
		if r.Header.Get("Upgrade") != "" {
			over = "socket"
		}
		heard.mu.Lock()
		heard.asks = append(heard.asks, over+" "+acct+" "+r.Header.Get("session-id")+" "+r.Header.Get("thread-id"))
		heard.mu.Unlock()
		if over == "POST" && acct == "acct-2" {
			io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(429)
			io.WriteString(w, `{"error":`+spent+`}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/compact") {
			io.ReadAll(r.Body)
			io.WriteString(w, `{"output":[{"type":"compaction","encrypted_content":"gAAAAAx"}]}`)
			return
		}
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return heard
}

// twoOfMagpies signs in two accounts magpie signs for, acct-2 asked before
// acct-3, with Codex's own sign-in off and a group "mine" of the model on
// them.
func twoOfMagpies(t *testing.T) {
	t.Helper()
	codexSignedIn(t, "spare@example.com", "third@example.com")
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Members: []string{"codex/gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetRouting("codex", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetLoginOn("codex", "me@example.com", false); err != nil {
		t.Fatal(err)
	}
}

// A Codex turn on magpie's accounts goes with the session and thread Codex
// named it by, to the account tried first and to the one it moves on to,
// asked by the model or by a group's name, over HTTP and over the socket.
// Signed for an account both went as the body's key: a subagent's turn
// named its parent's thread, and a review's a session of its key's name.
func TestCodexTurnKeepsItsIDsOnEveryAccount(t *testing.T) {
	for _, over := range []string{"POST", "socket"} {
		for _, model := range []string{"gpt-5.5", "mine"} {
			for _, k := range codexKinds {
				t.Run(over+"/"+model+"/"+k.name, func(t *testing.T) {
					twoOfMagpies(t)
					heard := idsBackend(t)
					if over == "socket" {
						socketOn(t)
					}
					req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(codexKindBody(model, k.thread, k.key)))
					req.Header = codexKindHeaders(k.subagent, k.thread)
					rec := httptest.NewRecorder()
					New().Handler().ServeHTTP(rec, req)
					if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
						t.Fatalf("%d %s", rec.Code, rec.Body.String())
					}
					ids := " th-parent " + k.thread
					if got, want := heard.got(), over+" acct-2"+ids+", "+over+" acct-3"+ids; got != want {
						t.Errorf("asked %s\nwant  %s", got, want)
					}
				})
			}
		}
	}
}

// The same turn on Codex's own socket to magpie, whose handshake names the
// ids, and a compaction asked of the backend's own route for one.
func TestCodexSocketAndCompactKeepTheIDs(t *testing.T) {
	for _, over := range []string{"POST", "socket"} {
		t.Run("Codex's socket, sent on over "+over, func(t *testing.T) {
			twoOfMagpies(t)
			heard := idsBackend(t)
			if over == "socket" {
				socketOn(t)
			}
			_, ts := sockServer(t)
			h := codexKindHeaders("collab_spawn", "th-child")
			h.Set("OpenAI-Beta", "responses_websockets=2026-02-06")
			c, _, err := dialSock(t, ts, CodexPath+"/responses", h)
			if err != nil {
				t.Fatal(err)
			}
			frame := `{"type":"response.create",` + codexKindBody("gpt-5.5", "th-child", "th-parent")[1:]
			if got := c.turn(frame); last(got).Get("type").String() != "response.completed" {
				t.Fatalf("%v", got)
			}
			if got, want := heard.got(), over+" acct-2 th-parent th-child, "+over+" acct-3 th-parent th-child"; got != want {
				t.Errorf("asked %s\nwant  %s", got, want)
			}
		})
	}
	t.Run("/responses/compact", func(t *testing.T) {
		twoOfMagpies(t)
		if err := provider.SetLoginOn("codex", "spare@example.com", false); err != nil {
			t.Fatal(err)
		}
		heard := idsBackend(t)
		req := httptest.NewRequest("POST", CodexPath+"/responses/compact",
			strings.NewReader(`{"model":"gpt-5.5","prompt_cache_key":"th-parent","input":[`+userHi+`]}`))
		req.Header = codexKindHeaders("compact", "th-child")
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		if got, want := heard.got(), "POST acct-3 th-parent th-child"; rec.Code != 200 || got != want {
			t.Errorf("%d, asked %s, want %s", rec.Code, got, want)
		}
	})
}

// Another agent's request on the same accounts is named by its key, or by
// one from how its conversation starts, whatever session it names itself:
// the ChatGPT backend finds its cached prompt by that (#1473).
func TestOtherAgentsTurnNamedByItsKey(t *testing.T) {
	twoOfMagpies(t)
	heard := idsBackend(t)
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(
		`{"model":"codex/gpt-5.5","stream":true,"prompt_cache_key":"its-key","input":[`+userHi+`]}`))
	req.Header.Set("Authorization", "Bearer "+TokenFor("opencode"))
	req.Header.Set("session-id", "its-session")
	req.Header.Set("thread-id", "its-thread")
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	if got, want := heard.got(), "POST acct-2 its-key its-key, POST acct-3 its-key its-key"; rec.Code != 200 || got != want {
		t.Errorf("%d, asked %s\nwant %s", rec.Code, got, want)
	}
}

// A ChatGPT API account (#933) is asked on OpenAI's API, which gets none of
// Codex's headers but the session and the thread: a subagent's thread there
// is its own too. Another agent's go as its key.
func TestChatGPTAPIKeepsCodexsIDs(t *testing.T) {
	f := &fake{t: t, reply: sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
		`data: {"type":"response.output_text.delta","delta":"pong"}`,
		`data: {"type":"response.completed","response":{"id":"r1","status":"completed","usage":{"input_tokens":7,"output_tokens":1}}}`)}
	siwcSignedIn(t, f)
	ask := func(path string, h http.Header, body string) http.Header {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header = h
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return f.head
	}
	h := codexKindHeaders("collab_spawn", "th-child")
	h.Set("Authorization", "Bearer "+TokenFor("codex"))
	h.Del("chatgpt-account-id")
	got := ask("/v1/responses", h, codexKindBody("chatgpt-api/gpt-5.5", "th-child", "th-parent"))
	if s, th := got.Get("session-id"), got.Get("thread-id"); s != "th-parent" || th != "th-child" {
		t.Errorf("Codex's subagent went as session %q thread %q", s, th)
	}
	for _, k := range []string{"x-codex-window-id", "x-openai-subagent", "x-client-request-id", "x-codex-parent-thread-id", "originator"} {
		if v := got.Get(k); v != "" {
			t.Errorf("%s %q sent to OpenAI's API", k, v)
		}
	}
	other := http.Header{}
	other.Set("Authorization", "Bearer "+TokenFor("opencode"))
	other.Set("session-id", "its-session")
	other.Set("thread-id", "its-thread")
	got = ask("/v1/responses", other, `{"model":"chatgpt-api/gpt-5.5","stream":true,"prompt_cache_key":"its-key","input":"ping"}`)
	if s, th := got.Get("session-id"), got.Get("thread-id"); s != "its-key" || th != "its-key" {
		t.Errorf("another agent's went as session %q thread %q", s, th)
	}
}
