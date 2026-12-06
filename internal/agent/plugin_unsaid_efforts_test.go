package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// MisesStudio on X: Kimi gives K3.1 Pro three levels, low, high and max,
// but an agent offered CodeArts' kimi-k3.1-pro through magpie at every
// level of its own, low to max. CodeArts' plugin says nothing of thinking,
// so the model was told it thinks with no levels, and each agent filled
// in its own ladder. The agents' writers are told the maker's three now:
// Alma's reasoningLevels, fx's reasoning_efforts, OpenCode's variants and
// Kun's supportedEfforts. A model whose maker has a thinking switch alone
// (mimo, #214) is still told it thinks with no levels.
func TestPluginUnsaidThinkerLevelsReachWriters(t *testing.T) {
	syncHome(t)
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	t.Setenv("MAGPIE_BUN", "")
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "moonshotai":{"id":"moonshotai","models":{"kimi-k3.1-pro":{"id":"kimi-k3.1-pro","reasoning":true,
	    "reasoning_options":[{"type":"effort","values":["low","high","max"]}],"limit":{"context":1000000}}}},
	  "xiaomi":{"id":"xiaomi","models":{"mimo-v2.6-flash":{"id":"mimo-v2.6-flash","reasoning":true,
	    "reasoning_options":[{"type":"toggle"}]}}},
	  "llmgateway":{"id":"llmgateway","models":{"mimo-v2.6-flash":{"id":"mimo-v2.6-flash","reasoning":true,
	    "reasoning_options":[{"type":"effort","values":["low","medium","high","max"]}]}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	spec := "@magpie-community/opencode-codearts-auth"
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		os.MkdirAll(settings.Dir(), 0o700)
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", map[string]map[string]any{"codearts": {"type": "api", "key": "k"}})
	plugin.UseCached([]plugin.Provider{{ID: "codearts", Spec: spec, Name: "CodeArts",
		Accounts: []plugin.Account{{Key: "codearts", Type: "api"}},
		Models: []plugin.Model{
			{ID: "kimi-k3.1-pro", Name: "Kimi K3.1 Pro", Image: true},
			{ID: "mimo-v2.6-flash", Name: "MiMo V2.6 Flash"},
		}}})
	t.Cleanup(plugin.Settle)

	model := func(agent, id string) catalog.Model {
		t.Helper()
		for _, m := range magpieModels(agent) {
			if m.ID == id {
				return m
			}
		}
		t.Fatalf("no %s in %s's list", id, agent)
		return catalog.Model{}
	}
	keys := func(o orderedJSON) []string {
		var out []string
		for _, p := range o {
			out = append(out, p.k)
		}
		return out
	}
	kimi, mimo := "codearts/kimi-k3.1-pro", "codearts/mimo-v2.6-flash"
	three := []string{"low", "high", "max"}

	if c := almaCaps(model("alma", kimi)); c["reasoning"] != true || !slices.Equal(asStrings(c["reasoningLevels"]), three) {
		t.Errorf("Alma told kimi-k3.1-pro %v", c)
	}
	if c := almaCaps(model("alma", mimo)); c["reasoning"] != true || c["reasoningLevels"] != nil {
		t.Errorf("Alma told mimo-v2.6-flash %v", c)
	}
	if got := keys(fxEfforts(model("fx", kimi).Efforts)); !slices.Equal(got, three) {
		t.Errorf("fx told kimi-k3.1-pro %v", got)
	}
	if got := keys(openCodeVariants(model("opencode", kimi).Efforts, false)); !slices.Equal(got, three) {
		t.Errorf("OpenCode told kimi-k3.1-pro %v", got)
	}
	if got := keys(openCodeVariants(model("opencode", mimo).Efforts, false)); len(got) != 0 {
		t.Errorf("OpenCode told mimo-v2.6-flash %v", got)
	}
	caps := kunModelCapabilities([]string{kimi}, nil)
	r, _ := caps[kimi]["reasoning"].(map[string]any)
	if levels := asStrings(r["supportedEfforts"]); !slices.Equal(levels, three) {
		t.Errorf("Kun told kimi-k3.1-pro %v", caps[kimi])
	}
}

// asStrings is v's strings, from []string or []any; nil for anything else.
func asStrings(v any) []string {
	switch v := v.(type) {
	case []string:
		return v
	case []any:
		var out []string
		for _, x := range v {
			s, _ := x.(string)
			out = append(out, s)
		}
		return out
	}
	return nil
}
