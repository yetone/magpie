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

// #10934: Command Code's Provider API requires CommandCode-Session-Id (or
// X-Claude-Code-Session-Id) on every request starting 2026-12-23. Magpie
// forwards the caller's session id across all protocols (/v1/messages,
// /v1/chat/completions, /v1/responses, and native passthrough), derives a
// deterministic conversation id when no session header is sent, honors a
// user-configured header, and sends nothing to other vendors.
func TestCommandCodeSessionHeader(t *testing.T) {
	const (
		chatMsgA   = `{"model":"m1","messages":[{"role":"user","content":"hello from turn 1"}]}`
		chatMsgA2  = `{"model":"m1","messages":[{"role":"user","content":"hello from turn 1"},{"role":"assistant","content":"hi"},{"role":"user","content":"turn 2"}]}`
		chatMsgB   = `{"model":"m1","messages":[{"role":"user","content":"a completely different chat"}]}`
		anthMsg    = `{"model":"m1","max_tokens":16,"messages":[{"role":"user","content":"hello anthropic"}]}`
		respMsg    = `{"model":"m1","input":"hello responses"}`
		respPCKMsg = `{"model":"m1","prompt_cache_key":"codex-thread-99","input":"hello responses"}`
	)

	run := func(proto provider.Protocol, preset, path, body string, hdr map[string]string, provHdr map[string]string) string {
		t.Helper()
		var reply string
		switch proto {
		case provider.Anthropic:
			reply = `{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`
		case provider.Responses:
			reply = `{"id":"resp_1","object":"response","status":"completed","model":"m1","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`
		default:
			reply = deepseekReply
		}
		f := &fake{t: t, reply: reply}
		up := setup(t, proto, f)
		p, _ := provider.Find("fake")
		p.Preset = preset
		p.Headers = provHdr
		switch proto {
		case provider.Anthropic:
			p.Anthropic = up.URL
		case provider.Responses:
			p.Responses = up.URL + "/v1"
		default:
			p.Chat = up.URL + "/v1"
		}
		if err := provider.Save(*p); err != nil {
			t.Fatal(err)
		}
		if code, resp := postWith(t, path, body, hdr); code != 200 {
			t.Fatalf("%s %s status %d: %s", proto, path, code, resp)
		}
		return f.head.Get(provider.CommandCodeSessionHeader)
	}

	// Agent session headers forwarded across all protocols
	for _, tc := range []struct {
		name  string
		proto provider.Protocol
		path  string
		body  string
		hdr   map[string]string
		want  string
	}{
		{"explicit header", provider.Chat, "/v1/chat/completions", chatMsgA, map[string]string{"CommandCode-Session-Id": "cc-direct-1"}, "cc-direct-1"},
		{"claude code", provider.Anthropic, "/v1/messages", anthMsg, map[string]string{"X-Claude-Code-Session-Id": "cc-uuid-1"}, "cc-uuid-1"},
		{"codex session_id", provider.Responses, "/v1/responses", respMsg, map[string]string{"session_id": "codex-sess-1"}, "codex-sess-1"},
		{"codex prompt_cache_key", provider.Responses, "/v1/responses", respPCKMsg, nil, "codex-thread-99"},
		{"opencode 1.x", provider.Chat, "/v1/chat/completions", chatMsgA, map[string]string{"x-opencode-session": "ses_oc1"}, "ses_oc1"},
		{"opencode 2.x", provider.Chat, "/v1/chat/completions", chatMsgA, map[string]string{"x-opencode-session-id": "ses_oc2"}, "ses_oc2"},
		{"pi affinity", provider.Anthropic, "/v1/messages", anthMsg, map[string]string{"x-session-affinity": "pi-sess-1"}, "pi-sess-1"},
		{"x-session-id", provider.Chat, "/v1/chat/completions", chatMsgA, map[string]string{"x-session-id": "amp-sess-1"}, "amp-sess-1"},
		{"session-id", provider.Chat, "/v1/chat/completions", chatMsgA, map[string]string{"session-id": "cursor-sess-1"}, "cursor-sess-1"},
		{"goose agent-session-id", provider.Chat, "/v1/chat/completions", chatMsgA, map[string]string{"agent-session-id": "goose-sess-1"}, "goose-sess-1"},
		{"dsh", provider.Chat, "/v1/chat/completions", chatMsgA, map[string]string{"x-deepseek-harness-session-id": "dsh-sess-1"}, "dsh-sess-1"},
		{"magpie session", provider.Chat, "/v1/chat/completions", chatMsgA, map[string]string{"X-Magpie-Session": "magpie-sess-1"}, "magpie-sess-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := run(tc.proto, "commandcode", tc.path, tc.body, tc.hdr, nil); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	// Deterministic conversation fallback when no header is sent: same across turns, different across conversations
	a1 := run(provider.Chat, "commandcode", "/v1/chat/completions", chatMsgA, nil, nil)
	a2 := run(provider.Chat, "commandcode", "/v1/chat/completions", chatMsgA2, nil, nil)
	b := run(provider.Chat, "commandcode", "/v1/chat/completions", chatMsgB, nil, nil)
	if !strings.HasPrefix(a1, "magpie-") || a1 != a2 || a1 == b {
		t.Errorf("derived sessions: turn1=%q turn2=%q other=%q", a1, a2, b)
	}

	// Non-ASCII and >256-byte session IDs are hashed deterministically to printable ASCII
	nonASCII := run(provider.Chat, "commandcode", "/v1/chat/completions", chatMsgA, map[string]string{"X-Session-Id": "中文会话-1"}, nil)
	if !strings.HasPrefix(nonASCII, "magpie-") || nonASCII != run(provider.Chat, "commandcode", "/v1/chat/completions", chatMsgA, map[string]string{"X-Session-Id": "中文会话-1"}, nil) {
		t.Errorf("non-ASCII session became %q", nonASCII)
	}
	tooLong := strings.Repeat("x", 300)
	longGot := run(provider.Chat, "commandcode", "/v1/chat/completions", chatMsgA, map[string]string{provider.CommandCodeSessionHeader: tooLong}, nil)
	if !strings.HasPrefix(longGot, "magpie-") || len(longGot) > 256 {
		t.Errorf("oversized session became %q (len %d)", longGot, len(longGot))
	}

	// User-configured provider header wins
	if got := run(provider.Chat, "commandcode", "/v1/chat/completions", chatMsgA, map[string]string{"X-Session-Id": "agent-1"}, map[string]string{"CommandCode-Session-Id": "user-pinned"}); got != "user-pinned" {
		t.Errorf("user-configured header got %q, want user-pinned", got)
	}

	// Other vendors do not receive CommandCode-Session-Id
	if got := run(provider.Chat, "deepseek", "/v1/chat/completions", chatMsgA, map[string]string{"X-Session-Id": "agent-1"}, nil); got != "" {
		t.Errorf("non-commandcode vendor got CommandCode-Session-Id %q", got)
	}

	// Native passthrough (/provider/<id>/chat/completions) also attaches CommandCode-Session-Id
	t.Run("native passthrough", func(t *testing.T) {
		var got string
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body)
			got = r.Header.Get(provider.CommandCodeSessionHeader)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, deepseekReply)
		}))
		defer up.Close()
		fresh(t)
		if err := provider.Save(provider.Provider{
			ID: "cc", Name: "Command Code", Preset: "commandcode", Key: "k",
			Chat: up.URL + "/provider/v1", Models: []string{"m1"},
		}); err != nil {
			t.Fatal(err)
		}
		if code, resp := postWith(t, "/v1/magpie/native/cc/provider/v1/chat/completions", chatMsgA, map[string]string{"X-Session-Id": "native-sess-1"}); code != 200 {
			t.Fatalf("native status %d: %s", code, resp)
		}
		if got != "native-sess-1" {
			t.Errorf("native got %q, want native-sess-1", got)
		}
	})
}

// #10934: HTTP 400 {"error":{"code":"session_id_required"}} fails over to
// another provider in a routing group (even across protocol translation),
// tries other providers ahead of same-provider mates, rests no key, and on a
// lone provider returns immediately without retrying in place.
func TestCommandCodeSessionIDRequiredGroupFailover(t *testing.T) {
	const errBody = `{"error":{"code":"session_id_required","message":"Missing CommandCode-Session-Id header"}}`

	// Classifier precision
	if !sessionIDRequired(400, []byte(errBody)) {
		t.Fatal("400 error.code=session_id_required not classified")
	}
	if !sessionIDRequired(400, []byte(`{"type":"error","error":{"type":"session_id_required","message":"missing"}}`)) {
		t.Fatal("400 error.type=session_id_required not classified")
	}
	for _, tc := range []struct {
		code int
		body string
	}{
		{400, `{"error":{"code":"invalid_request_error","message":"bad param"}}`},
		{403, errBody},
		{500, errBody},
		{400, `not json`},
	} {
		if sessionIDRequired(tc.code, []byte(tc.body)) {
			t.Fatalf("falsely classified %d %s", tc.code, tc.body)
		}
	}
	// passing() must NOT retry session_id_required in place on the same candidate
	if _, ok := passing(400, http.Header{}, []byte(errBody), 0); ok {
		t.Fatal("passing() wants to retry session_id_required in place")
	}

	// Group failover: [commandcode key1, commandcode key2, backup/m]
	// -> backup answers immediately before trying commandcode key2, and no commandcode key rests.
	t.Run("group failover skips mates and rests nobody", func(t *testing.T) {
		fresh(t)
		var mu sync.Mutex
		var ccKeys []string
		ccUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body)
			mu.Lock()
			ccKeys = append(ccKeys, r.Header.Get("Authorization"))
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, errBody)
		}))
		defer ccUp.Close()
		if err := provider.Save(provider.Provider{
			ID: "cc", Name: "Command Code", Preset: "commandcode",
			Key:  "k1",
			Keys: []provider.KeyAccount{{Key: "k2", Name: "k2"}},
			Chat: ccUp.URL + "/provider/v1", Models: []string{"m1"},
		}); err != nil {
			t.Fatal(err)
		}
		b := &scripted{replies: []reply{{200, "", chatOK}}}
		scriptedOn(t, "backup", provider.Chat, b)
		if err := provider.SaveGroup(provider.Group{
			Name:    "cc-fallback",
			Members: []string{"cc/m1", "backup/m"},
			Routing: provider.Ordered,
		}); err != nil {
			t.Fatal(err)
		}
		s := New()
		code, body := postAs(t, s, "", `{"model":"group/cc-fallback","messages":[{"role":"user","content":"hi"}]}`)
		mu.Lock()
		nCC := len(ccKeys)
		mu.Unlock()
		if code != http.StatusOK || b.n != 1 || nCC != 1 {
			t.Fatalf("group: %d %s (cc asked %d times, backup %d)", code, body, nCC, b.n)
		}
		r := lastRoute(s)
		if len(r.Tries) != 2 || r.Tries[0].Status != http.StatusBadRequest || r.Status != http.StatusOK {
			t.Fatalf("route %d, tries %+v", r.Status, r.Tries)
		}
		if f := r.Tries[0]; f.Rest != nil && f.Rest.By != "off" {
			t.Fatalf("cc try rested %+v", f.Rest)
		}
		for _, rid := range restingNow(t) {
			if _, ok := restOf(rid); ok && strings.HasPrefix(rid, "cc") {
				t.Fatalf("cc resting after session_id_required: %s", rid)
			}
		}
	})

	// Cross-protocol translation: Anthropic client -> Command Code Chat 400 session_id_required -> Anthropic backup
	t.Run("cross-protocol translation preserves session_id_required failover", func(t *testing.T) {
		fresh(t)
		ccUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, errBody)
		}))
		defer ccUp.Close()
		anthUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"msg_ok","type":"message","role":"assistant","model":"m2","content":[{"type":"text","text":"fallback ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":2}}`)
		}))
		defer anthUp.Close()
		if err := provider.Save(provider.Provider{
			ID: "cc", Name: "Command Code", Preset: "commandcode", Key: "k1",
			Chat: ccUp.URL + "/provider/v1", Models: []string{"m1"},
		}); err != nil {
			t.Fatal(err)
		}
		if err := provider.Save(provider.Provider{
			ID: "anth", Name: "Anthropic", Key: "k2",
			Anthropic: anthUp.URL, Models: []string{"m2"},
		}); err != nil {
			t.Fatal(err)
		}
		if err := provider.SaveGroup(provider.Group{
			Name:    "cc-anth",
			Members: []string{"cc/m1", "anth/m2"},
			Routing: provider.Ordered,
		}); err != nil {
			t.Fatal(err)
		}
		s := New()
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"group/cc-anth","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "fallback ok") {
			t.Fatalf("translated group: %d %s", rec.Code, rec.Body.String())
		}
	})

	// Lone provider: returns 400 immediately, asked once, rests nobody
	t.Run("lone provider returns immediately without retry or rest", func(t *testing.T) {
		fresh(t)
		asked := 0
		ccUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body)
			asked++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, errBody)
		}))
		defer ccUp.Close()
		if err := provider.Save(provider.Provider{
			ID: "cc", Name: "Command Code", Preset: "commandcode", Key: "k1",
			Chat: ccUp.URL + "/provider/v1", Models: []string{"m1"},
		}); err != nil {
			t.Fatal(err)
		}
		s := New()
		code, _ := postAs(t, s, "", `{"model":"cc/m1","messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusBadRequest || asked != 1 {
			t.Fatalf("lone: code=%d asked=%d, want 400 asked=1", code, asked)
		}
		for _, rid := range restingNow(t) {
			if _, ok := restOf(rid); ok && strings.HasPrefix(rid, "cc") {
				t.Fatalf("lone cc rested: %s", rid)
			}
		}
	})
}
