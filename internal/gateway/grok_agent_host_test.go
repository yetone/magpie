package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Grok Build 2.0's unified channel runs its turns in an agent host of
// Cursor's local loop (xai-grok-agent-host.cjs --local-loop), which reaches
// the gateway with Cursor's runtime User-Agent, so on magpie's plain key its
// turns were Cursor Private Inference's in Usage, Routing and the Daily AI
// Statement (#8838, xxm459259 on X). magpie writes Grok Build's model tables
// with a key naming it (agent.grokModelTables), read before the User-Agent:
// those turns are Grok Build's, and its /models still has the fields
// Cursor's runtime picks each model's API and limits from. Cursor Private
// Inference itself, on its own key, the plain one or none, stays
// cursor-local. The agent host's exact User-Agent wasn't captured (2.0.9's
// unified build isn't published where it can be fetched); Cursor's runtime
// sends "Cursor-CLI/unknown" unless told another (cursor-local-agent-runtime
// in Cursor 3.12.6), and any User-Agent beginning "Cursor" is read the same.
func TestGrokAgentHostIsGrok(t *testing.T) {
	setup(t, provider.Anthropic, &fake{})
	for _, c := range []struct {
		name, key, ua, want string
	}{
		{"grok's agent host, magpie's key for it", TokenFor("grok"), "Cursor-CLI/unknown", "grok"},
		{"grok's agent host, a versioned runtime", TokenFor("grok"), "Cursor-CLI/2026.11.20 (darwin arm64)", "grok"},
		{"kigi on the same tables", TokenFor("kigi"), "Cursor-CLI/unknown", "kigi"},
		{"grok build's own shell", Token, "xai-grok-build/2.0.9", usage.AgentOf("xai-grok-build/2.0.9")},
		{"cursor private inference, its key", TokenFor("cursor-local"), "Cursor-CLI/unknown", "cursor-local"},
		{"cursor private inference, the plain key", Token, "Cursor-CLI/unknown", "cursor-local"},
		{"cursor private inference, cursor's app", Token, "Cursor/3.23.12", "cursor-local"},
		{"cursor private inference, no key", "", "Cursor-CLI/unknown", "cursor-local"},
	} {
		req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
		if c.key != "" {
			req.Header.Set("Authorization", "Bearer "+c.key)
		}
		req.Header.Set("User-Agent", c.ua)
		if got := agentOf(req); got != c.want {
			t.Errorf("%s: agentOf = %q, want %q", c.name, got, c.want)
		}
	}

	// /models, asked by the agent host on Grok Build's key, has the API
	// each model is served on and its limits, as Cursor Private
	// Inference's does; Grok Build's own shell, the same key, has neither
	list := func(key, ua string) map[string]map[string]any {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/models", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("User-Agent", ua)
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(rec.Body.String())
		}
		got := map[string]map[string]any{}
		for _, d := range out.Data {
			got[d["id"].(string)] = d
		}
		return got
	}
	host := list(TokenFor("grok"), "Cursor-CLI/unknown")["fake/m1"]
	if host == nil {
		t.Fatalf("the agent host's list has no fake/m1")
	}
	if types, _ := host["api_types"].([]any); len(types) != 1 || types[0] != "anthropic_messages" {
		t.Errorf("the agent host's api_types = %v", host["api_types"])
	}
	if c, _ := host["capabilities"].(map[string]any); c["supports_tool_use"] != true || c["supports_streaming"] != true {
		t.Errorf("the agent host's capabilities = %v", host["capabilities"])
	}
	shell := list(TokenFor("grok"), "xai-grok-build/2.0.9")["fake/m1"]
	if shell == nil || shell["api_types"] != nil || shell["capabilities"] != nil {
		t.Errorf("grok build's own shell: %v", shell)
	}
}
