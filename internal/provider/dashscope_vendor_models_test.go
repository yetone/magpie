package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
)

// Model Studio's Messages API serves the models Alibaba deploys itself;
// one it forwards to its vendor, named vendor/model, is served on chat
// completions alone (#10597). Other vendors' slashed names are left to
// what their lists say.
func TestDashScopeVendorModelsListedOnChat(t *testing.T) {
	qwen := Provider{ID: "qwen-cn", Preset: "qwen-cn", Chat: "https://dashscope.aliyuncs.com/compatible-mode/v1", Anthropic: "https://dashscope.aliyuncs.com/apps/anthropic"}
	ws := Provider{ID: "ws", Chat: "https://ws1.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Anthropic: "https://ws1.cn-beijing.maas.aliyuncs.com/apps/anthropic"}
	for _, p := range []Provider{qwen, ws} {
		for _, m := range []string{"kimi/kimi-k3.1-pro", "MiniMax/MiniMax-M4", "ZHIPU/GLM-5.4"} {
			if got := p.ListedAPIs(m); !slices.Equal(got, []Protocol{Chat}) {
				t.Errorf("%s %s: %v, want chat alone", p.ID, m, got)
			}
		}
		if got := p.ListedAPIs("qwen3.8-max"); got != nil {
			t.Errorf("%s qwen3.8-max: %v, want not known", p.ID, got)
		}
	}
	for _, p := range []Provider{
		{ID: "openrouter", Preset: "openrouter", Chat: "https://openrouter.ai/api/v1", Anthropic: "https://openrouter.ai/api"},
		{ID: "relay", Chat: "https://relay.example/v1", Anthropic: "https://relay.example"},
	} {
		if got := p.ListedAPIs("moonshotai/kimi-k3"); got != nil {
			t.Errorf("%s: %v, want not known", p.ID, got)
		}
	}
}

// Tested as Claude Code, such a model is asked as the gateway asks it for
// Claude Code: on chat completions, under its own name, without Claude
// Code's headers, which go on Messages alone. Alibaba's own model is
// still asked on Messages as Claude Code asks.
func TestDashScopeVendorModelTestedAsClaudeCode(t *testing.T) {
	oneHome(t)
	SawClient(ClientClaudeCode, http.Header{"User-Agent": {"claude-cli/2.1.0 (external, cli)"}, "X-App": {"cli"}}, nil)
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, r.URL.Path+" "+gjson.GetBytes(b, "model").String()+" "+r.Header.Get("User-Agent"))
		mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/messages") && strings.Contains(gjson.GetBytes(b, "model").String(), "/") {
			rw.WriteHeader(http.StatusBadRequest)
			_, _ = rw.Write([]byte("event:error\ndata:{\"code\":\"InvalidParameter\",\"message\":\"The model `kimi/kimi-k3.1-pro` does not exist or you do not have access to it.\"}\n\n"))
			return
		}
		rw.Header().Set("Content-Type", "text/event-stream")
		_, _ = rw.Write([]byte("data: {}\n\n"))
	}))
	defer srv.Close()
	p := Provider{ID: "qwen-cn", Name: "Qwen (China)", Preset: "qwen-cn", Key: "k", Models: []string{"kimi/kimi-k3.1-pro", "qwen3.8-max"},
		Chat: srv.URL + "/compatible-mode/v1", Anthropic: srv.URL + "/apps/anthropic"}
	for _, c := range []struct {
		model, path string
		proto       Protocol
		cc          bool
	}{
		{"kimi/kimi-k3.1-pro", "/compatible-mode/v1/chat/completions", Chat, false},
		{"qwen3.8-max", "/apps/anthropic/v1/messages", Anthropic, true},
	} {
		rs := p.TestModels(TestAs(context.Background(), ClientClaudeCode), []string{c.model})
		mu.Lock()
		got := asked
		asked = nil
		mu.Unlock()
		if len(rs) != 1 || !rs[0].OK || rs[0].Protocol != c.proto || len(got) != 1 ||
			!strings.HasPrefix(got[0], c.path+" "+c.model+" ") || strings.Contains(got[0], "claude-cli") != c.cc {
			t.Errorf("%s: results %+v, asked %q", c.model, rs, got)
		}
	}
}
