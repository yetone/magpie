package plugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A plugin's model carrying maxContext — either from its config hook or from
// its provider.models hook (MiniMax Code's DeepSeek-Flash: 400K default, 1M at
// higher usage) — reaches magpie as Model.MaxContext; non-integer or negative
// values are dropped.
func TestHostForwardsModelMaxContext(t *testing.T) {
	sandbox(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"opencode-maxctx-auth","version":"1.0.0","type":"module","main":"index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(`export const MaxCtx = async () => ({
  config: async (cfg) => {
    cfg.provider ??= {}
    cfg.provider.maxctx ??= {
      name: "MaxCtx",
      npm: "@ai-sdk/openai-compatible",
      api: "http://127.0.0.1:9/v1",
      models: {
        "cfg-model": { name: "Cfg Model", limit: { context: 400000, output: 128000 }, maxContext: 1000000 },
        "bad-model": { name: "Bad Model", limit: { context: 200000, output: 64000 }, maxContext: -5 },
      },
    }
  },
  provider: {
    id: "maxctx",
    async models(p) {
      return {
        ...p.models,
        "hook-model": {
          id: "hook-model",
          providerID: "maxctx",
          name: "Hook Model",
          api: { id: "hook-model", url: "http://127.0.0.1:9/v1", npm: "@ai-sdk/openai-compatible" },
          status: "active",
          limit: { context: 400000, output: 128000 },
          maxContext: 1000000,
          capabilities: { reasoning: true, input: { text: true }, output: { text: true } },
        },
        "float-model": {
          id: "float-model",
          providerID: "maxctx",
          name: "Float Model",
          api: { id: "float-model", url: "http://127.0.0.1:9/v1", npm: "@ai-sdk/openai-compatible" },
          status: "active",
          limit: { context: 200000, output: 64000 },
          maxContext: 1234.5,
          capabilities: { reasoning: false, input: { text: true }, output: { text: true } },
        },
      }
    },
  },
  auth: { provider: "maxctx", methods: [{ type: "api", label: "API key" }] },
})
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := Add(ctx, filepath.Join(dir, "index.js")); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "maxctx", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	Cached()
	Refreshed()
	var got map[string]Model
	for _, p := range Cached() {
		if p.ID == "maxctx" {
			got = map[string]Model{}
			for _, m := range p.Models {
				got[m.ID] = m
			}
		}
	}
	if len(got) == 0 {
		t.Fatal("maxctx provider not listed")
	}
	for id, want := range map[string]int{
		"cfg-model":   1_000_000,
		"hook-model":  1_000_000,
		"bad-model":   0,
		"float-model": 0,
	} {
		if m, ok := got[id]; !ok || m.MaxContext != want {
			t.Errorf("%s: ok=%v maxContext=%d, want %d", id, ok, m.MaxContext, want)
		}
	}
}
