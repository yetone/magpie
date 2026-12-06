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

// OpenCode 2.4.4 sends a subagent's requests as a child session's: its
// own id in x-opencode-session-id, its parent's in
// x-opencode-parent-session-id and x-parent-session-id, and the parent's
// as the affinity in x-opencode-session, x-session-affinity and
// x-session-id (packages/core/src/session/model-request.ts, affinity.ts).
// magpie sent every subagent's request as its conversation's own turn
// (CorrectRoad on X). Asked of a paid model of OpenCode Go's, which gets
// OpenCode's headers and sessions, from Claude Code, Codex and OpenCode.
func TestOpenCodeSubagentIsAChildSession(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Key: "sk-go-users-own",
		Chat: provider.OpenCodeGoChat, Responses: provider.OpenCodeGoChat, Anthropic: provider.OpenCodeGoAnthropic,
		Models: []string{"kimi-k3"}}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var sent []http.Header
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		_, _ = io.Copy(io.Discard, r.Body)
		r.Body.Close()
		mu.Lock()
		sent = append(sent, r.Header.Clone())
		mu.Unlock()
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(streamFor(r.URL.Path, "ok")))}, nil
	})}
	ask := func(path, body string, h map[string]string) http.Header {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range h {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		mu.Lock()
		defer mu.Unlock()
		if rec.Code != 200 || len(sent) == 0 {
			t.Fatalf("%s %v: %d %s", path, h, rec.Code, rec.Body)
		}
		return sent[len(sent)-1]
	}
	claude := func(h map[string]string) http.Header {
		h["anthropic-version"] = "2023-06-01"
		h["x-claude-code-session-id"] = "conversation-1"
		return ask("/v1/messages", `{"model":"go/kimi-k3","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, h)
	}
	codex := func(h map[string]string) http.Header {
		return ask("/v1/responses", `{"model":"go/kimi-k3","stream":true,"input":[{"role":"user","content":"hi"}]}`, h)
	}
	child := func(name string, h http.Header, parent string) string {
		t.Helper()
		id := h.Get("x-opencode-session-id")
		if id == "" || id == parent {
			t.Fatalf("%s: session %q, parent %q", name, id, parent)
		}
		for _, k := range []string{"x-opencode-parent-session-id", "x-parent-session-id", "x-opencode-session", "x-session-affinity", "x-session-id"} {
			if h.Get(k) != parent {
				t.Errorf("%s: %s %q, want the parent's %q", name, k, h.Get(k), parent)
			}
		}
		return id
	}
	root := func(name string, h http.Header) string {
		t.Helper()
		id := h.Get("x-opencode-session-id")
		if id == "" || h.Get("x-opencode-parent-session-id") != "" || h.Get("x-parent-session-id") != "" {
			t.Fatalf("%s: a conversation's own turn sent as a child: %v", name, h)
		}
		for _, k := range []string{"x-opencode-session", "x-session-affinity", "x-session-id"} {
			if h.Get(k) != id {
				t.Errorf("%s: %s %q, want its own %q", name, k, h.Get(k), id)
			}
		}
		return id
	}

	conv := root("Claude Code's turn", claude(map[string]string{}))
	agent := child("Claude Code's subagent", claude(map[string]string{"x-claude-code-agent-id": "agent-a"}), conv)
	if again := child("its next request", claude(map[string]string{"x-claude-code-agent-id": "agent-a"}), conv); again != agent {
		t.Errorf("a subagent's requests went under two sessions: %q, %q", agent, again)
	}
	child("a subagent's subagent", claude(map[string]string{"x-claude-code-agent-id": "agent-b", "x-claude-code-parent-agent-id": "agent-a"}), agent)
	if root("Claude Code's next turn", claude(map[string]string{})) != conv {
		t.Error("the conversation's session changed after its subagents")
	}

	main := root("Codex's turn", codex(map[string]string{"session_id": "thread-main"}))
	child("Codex's subagent", codex(map[string]string{"session_id": "thread-child",
		"x-codex-turn-metadata": `{"thread_source":"subagent","parent_thread_id":"thread-main"}`}), main)

	// OpenCode's own child session, through magpie, as it named it
	own := ask("/v1/chat/completions", `{"model":"go/kimi-k3","stream":true,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"x-opencode-session-id": agent, "x-opencode-parent-session-id": conv, "x-opencode-session": conv})
	if child("OpenCode's own child", own, conv) != agent {
		t.Errorf("OpenCode's own child session became %q", own.Get("x-opencode-session-id"))
	}
}
