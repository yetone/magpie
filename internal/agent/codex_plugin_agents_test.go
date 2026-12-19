package agent

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// A Responses plugin can ask for V1 on the models whose V2 tasks its
// subagents cannot read (#10456). All catalogs must tell Codex the same
// thing, even when Ultra would have selected V2.
func TestCodexPluginAgentsV1(t *testing.T) {
	home := syncHome(t)
	t.Setenv("MAGPIE_BUN", testenv.Bun(t))
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	t.Cleanup(plugin.Settle)
	path := filepath.Join(home, "demo", "index.js")
	writeFile(t, path, `export default async () => ({
  auth: { provider: "demo", methods: [{ type: "api", label: "Key" }] },
  config(cfg) {
    cfg.provider.demo = {
      npm: "@ai-sdk/openai", api: "http://127.0.0.1:1/v1",
      models: { static: { reasoning: true, variants: { high: {} }, multiAgentVersion: "v1" } }
    }
  },
  provider: {
    id: "demo",
    models(p) {
      const model = { capabilities: { reasoning: true }, variants: { high: {}, ultra: {} } }
      return {
        ...p.models,
        dynamic: { ...model, multiAgentVersion: "v1" },
        plain: model,
        invalid: { ...model, multiAgentVersion: ["v1"] }
      }
    }
  }
})`)
	ctx := t.Context()
	if _, err := plugin.Add(ctx, path); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.APIKey(ctx, "demo", 0, nil, "test", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if err := codex(home).Fields[0].Set("demo/dynamic"); err != nil {
		t.Fatal(err)
	}
	check := func(source string, raw []byte) {
		t.Helper()
		var list struct {
			Models []struct {
				Slug    string `json:"slug"`
				Version string `json:"multi_agent_version"`
			}
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, m := range list.Models {
			got[m.Slug] = m.Version
		}
		for id, want := range map[string]string{"demo/static": "v1", "demo/dynamic": "v1", "demo/plain": "v2", "demo/invalid": "v2"} {
			if got[id] != want {
				t.Errorf("%s: %s multi_agent_version = %q, want %q", source, id, got[id], want)
			}
		}
	}
	check("disk", []byte(readFile(filepath.Join(home, ".codex", "magpie-models.json"))))
	t3 := filepath.Join(home, "settings.json")
	if err := t3CodexCatalogPut(t3); err != nil {
		t.Fatal(err)
	}
	check("T3 Code", []byte(readFile(t3CodexCatalog(t3))))
	shown, _ := provider.CatalogFor("codex")
	check("gateway", codexcat.Catalog(provider.CodexCatalog(shown)))
}
