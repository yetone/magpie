package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/agentplug"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// A plugin agent's settings reach the Agents page as the agent's own
// fields, each with what the GUI draws it from: its type, its words in
// every language the plugin gave, its default (shown, never written),
// and where it is written.
func TestPluginAgentSettingsSentAsOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	dir := filepath.Join(home, "plugins", "split")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"split","magpie":{"agent":"./agent.js"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "agent.js"), []byte(`
export const agent = { id: "split", config: "~/.split.json", model: "model",
  settings: [
    { key: "unlisted", type: "choice", label: "Models not in the list go to", labels: { zh: "列表外的模型发往" }, hint: "Claude names go upstream.", hints: { zh: "claude 名字始终发上游。" },
      options: [{ value: "magpie" }, { value: "upstream", label: "Upstream", labels: { zh: "上游" } }] },
    { key: "list-models", type: "toggle", label: "List models", path: "split.listModels", advanced: true },
  ] };
export function connect({ gateway }) { return { base: gateway.v1 }; }
`), 0o644)
	os.MkdirAll(settings.Dir(), 0o755)
	b, _ := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: dir}}})
	os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o644)
	os.WriteFile(filepath.Join(home, ".split.json"), []byte(`{"unlisted": "upstream"}`), 0o644)
	agentplug.Reload()
	t.Cleanup(agentplug.Reload)

	a, err := agent.Find("split")
	if err != nil {
		t.Fatal(err)
	}
	vals := a.Values()
	for _, f := range agentFields(a, vals) {
		if f.Setting != nil {
			t.Errorf("%s is among the row's pickers", f.Key)
		}
	}
	own := ownFields(a, vals)
	if len(own) != 2 {
		t.Fatalf("own: %+v", own)
	}
	u, l := own[0], own[1]
	if u.Key != "unlisted" || u.Value != "upstream" || u.Setting == nil || u.Setting.Type != "choice" || u.Setting.Default != "magpie" ||
		u.Setting.Labels["zh"] != "列表外的模型发往" || u.Setting.Hints["zh"] == "" || len(u.Setting.Options) != 2 ||
		u.Setting.Options[0].Label != "magpie" || u.Setting.Options[1].Labels["zh"] != "上游" || u.Setting.File != "~/.split.json" || u.Setting.Path != "unlisted" {
		t.Fatalf("choice: %+v %+v", u, u.Setting)
	}
	if l.Key != "list-models" || l.Value != "" || l.Setting.Default != "false" || !l.Setting.Advanced || l.Setting.Path != "split.listModels" {
		t.Fatalf("toggle: %+v %+v", l, l.Setting)
	}
	j, _ := json.Marshal(own)
	if !strings.Contains(string(j), `"setting":{"type":"choice"`) {
		t.Fatalf("json: %s", j)
	}
}
