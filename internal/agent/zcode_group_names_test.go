package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// ZCode 4 shows a provider's model by its id alone and its rules take no
// name, so a routing group of the user's goes into ZCode's rules by its
// name, which the gateway takes back as the group's (煮酒 on Discord:
// groups showed as group/… in ZCode). A name that would bring a request
// elsewhere keeps group/<id>; a rule set on a group under its old id
// moves to the name; a subagent's model goes by the same id.
func TestZCodeListsRoutingGroupsByName(t *testing.T) {
	home, _ := listsSandbox(t)
	for _, g := range []provider.Group{
		{ID: "fast", Name: "快速组", Members: []string{"deepseek/flash"}},
		{ID: "pool", Name: "DS Pool", Members: []string{"deepseek/pro"}},
		// a model deepseek serves goes by it: the group keeps its id
		{ID: "pro-pool", Name: "pro", Members: []string{"deepseek/pro"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	if gid, ok := provider.GroupFor("快速组"); !ok || gid != "group/fast" {
		t.Fatalf("a group's Chinese name names %q, %v", gid, ok)
	}
	dir := filepath.Join(home, ".zcode", "v2")
	rules := filepath.Join(dir, "provider_config.json")
	os.MkdirAll(dir, 0o755)
	// set by hand in ZCode while it was listed as group/pool
	os.WriteFile(rules, []byte(`{"schemaVersion":1,"config":{"modelConfigRules":{"manualProviderModelRules":[{"providerId":"magpie","modelId":"group/pool","config":{"enabled":true,"properties":{"contextWindow":4242}}}]}}}`), 0o600)
	a := zcode(home)
	if err := a.Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	var d struct {
		Config struct {
			ProviderConfigRules struct {
				ProviderRules []struct {
					ProviderID string `json:"providerId"`
					Config     struct {
						Personal []string `json:"personalModelIds"`
					} `json:"config"`
				} `json:"providerRules"`
			} `json:"providerConfigRules"`
			ModelConfigRules struct {
				ProviderModelRules       []map[string]any `json:"providerModelRules"`
				ManualProviderModelRules []map[string]any `json:"manualProviderModelRules"`
			} `json:"modelConfigRules"`
		} `json:"config"`
	}
	b, _ := os.ReadFile(rules)
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	pr := d.Config.ProviderConfigRules.ProviderRules
	if len(pr) != 1 || pr[0].ProviderID != magpieID {
		t.Fatalf("magpie's provider rule: %s", b)
	}
	ids := pr[0].Config.Personal
	for _, want := range []string{"快速组", "DS Pool", "group/pro-pool"} {
		if !slices.Contains(ids, want) {
			t.Errorf("ZCode doesn't list %q: %v", want, ids)
		}
	}
	for _, gone := range []string{"group/fast", "group/pool", "pro"} {
		if slices.Contains(ids, gone) {
			t.Errorf("ZCode lists %q: %v", gone, ids)
		}
	}
	var ruled []string
	for _, r := range d.Config.ModelConfigRules.ProviderModelRules {
		ruled = append(ruled, r["modelId"].(string))
	}
	if !slices.Contains(ruled, "快速组") || slices.Contains(ruled, "group/fast") {
		t.Errorf("model rules under %v", ruled)
	}
	if slices.Contains(ruled, "DS Pool") {
		t.Errorf("DS Pool, set by hand, got a recommended rule too: %v", ruled)
	}
	man := d.Config.ModelConfigRules.ManualProviderModelRules
	if len(man) != 1 || man[0]["modelId"] != "DS Pool" {
		t.Fatalf("the rule set by hand stayed under its old id: %s", b)
	}
	if w := man[0]["config"].(map[string]any)["properties"].(map[string]any)["contextWindow"]; w != float64(4242) {
		t.Fatalf("the rule set by hand lost its window: %s", b)
	}

	// a second sync changes nothing
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if b2, _ := os.ReadFile(rules); string(b2) != string(b) {
		t.Fatalf("a sync rewrote the rules:\n%s\n%s", b, b2)
	}

	if err := a.Apply("subagent", "group/fast"); err != nil {
		t.Fatal(err)
	}
	state := zcodeStateFile(a)
	if m, _ := edit.GetJSON(state, zcodeOv+"Explore.modelId"); m != "快速组" {
		t.Fatalf("the subagent's model went in as %q", m)
	}
	if v := a.Field("subagent").Get(); v != "group/fast" {
		t.Fatalf("the subagent field reads %q", v)
	}
}
