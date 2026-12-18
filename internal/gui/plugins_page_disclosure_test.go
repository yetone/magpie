package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

func TestPluginsPageListsLocalReadersWithoutStartingHost(t *testing.T) {
	cfg := pluginsSandbox(t)
	t.Setenv("MAGPIE_BUN", "")
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	plugin.UseCached([]plugin.Provider{})
	t.Cleanup(func() { plugin.UseCached(nil) })
	if plugin.HasBun() {
		t.Fatal("the sandbox unexpectedly has Bun")
	}
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, main, hooks, service string
		wantHooks, wantService     bool
	}{
		{"page", "", "", "", false, false},
		{"hooks", "", `,"hooks":"./office.hooks.mjs"`, "", true, false},
		{"service", `,"main":"./service.mjs"`, "", `,"service":{"port":3477}`, false, true},
		{"both", `,"main":"./service.mjs"`, `,"hooks":"./office.hooks.mjs"`, `,"service":{"port":3477}`, true, true},
		{"page-only-service", "", "", `,"service":{"port":3477}`, false, false},
		{"invalid-service", `,"main":"./service.mjs"`, "", `,"service":{"port":0}`, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			pkg := `{"name":"office"` + c.main + `,"magpie":{"page":{"title":"Office","titles":{"zh":"办公"},"file":"index.html"` + c.service + `}` + c.hooks + `}}`
			for file, body := range map[string]string{"package.json": pkg, "index.html": "<p>Office</p>"} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, off := range []bool{false, true} {
				b, _ := json.Marshal(map[string]any{"plugins": []plugin.Entry{{Spec: dir, Off: off}}})
				if err := os.WriteFile(filepath.Join(cfg, "plugins.json"), b, 0o600); err != nil {
					t.Fatal(err)
				}
				state := pluginsState(t.Context(), nil)
				if len(state.Plugins) != 1 || state.Plugins[0].Page == nil {
					t.Fatalf("page state = %+v", state.Plugins)
				}
				b, _ = json.Marshal(state.Plugins[0].Page)
				var p map[string]any
				if err := json.Unmarshal(b, &p); err != nil {
					t.Fatal(err)
				}
				if (p["hooks"] == true) != c.wantHooks || (p["service"] == true) != c.wantService {
					t.Errorf("off=%v: page disclosure = %s, want hooks=%v service=%v", off, b, c.wantHooks, c.wantService)
				}
				// its title by language, which names the plugin in its
				// Remove when nothing else does, as its tab does (chen)
				if ts, _ := p["titles"].(map[string]any); p["title"] != "Office" || ts["zh"] != "办公" {
					t.Errorf("off=%v: page title = %s, want Office and zh 办公", off, b)
				}
				if plugin.Running() {
					t.Fatal("reading the manifest started the plugin host")
				}
			}
		})
	}
	// A missing or invalid manifest is unknown, never an empty permission list
	for _, body := range []string{"", "{", `{"magpie":{"page":{"title":"Office","file":"index.html"},"hooks":[]}}`} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>Office</p>"), 0o600); err != nil {
			t.Fatal(err)
		}
		if body != "" {
			if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		b, _ := json.Marshal(map[string]any{"plugins": []plugin.Entry{{Spec: dir, Off: true}}})
		if err := os.WriteFile(filepath.Join(cfg, "plugins.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		state := pluginsState(t.Context(), nil)
		if len(state.Plugins) != 1 || state.Plugins[0].Page != nil {
			t.Fatalf("unknown manifest %q supplied a page permission claim: %+v", body, state.Plugins)
		}
	}
	if err := os.WriteFile(filepath.Join(cfg, "plugins.json"), []byte(`{"plugins":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
}
