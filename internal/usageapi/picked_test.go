package usageapi

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// shisheng00 on X: Fireworks Nexus's auto is one model to ask and many
// that answer. The Usage page's Models list names a row of a model auto
// picked "auto → <model>" and says the router it asked (asked), so its
// price and clear act on auto's calls; a model asked by its own name has
// no asked and keeps its own name.
func TestModelsNameTheRouterAndTheModelItPicked(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	now := time.Now()
	for i, r := range []usage.Record{
		{Provider: "fireworks-nexus", Model: "auto", Served: "accounts/fireworks/models/kimi-k2p6", Input: 100},
		{Provider: "fireworks-nexus", Model: "glm-5", Served: "glm-5", Input: 10},
	} {
		r.Time, r.Agent, r.Status = now.Add(-time.Duration(i+1)*time.Minute), "codex", 200
		usage.Append(r)
	}
	b, err := json.Marshal(State(usage.All).Models)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	byName := map[string]map[string]any{}
	for _, g := range got {
		byName[g["name"].(string)] = g
	}
	auto := byName["auto → accounts/fireworks/models/kimi-k2p6"]
	if auto == nil || auto["asked"] != "auto" || auto["model"] != "accounts/fireworks/models/kimi-k2p6" || auto["provider"] != "fireworks-nexus" {
		t.Fatalf("auto's row: %v (all %s)", auto, b)
	}
	own := byName["glm-5"]
	if own == nil || own["asked"] != nil || own["model"] != "glm-5" {
		t.Fatalf("glm-5's row: %v (all %s)", own, b)
	}
}

// The Model speed table names a row of a model auto picked as the Models
// list does, "auto → <model>", with the router beside it (asked), in its
// Models view and at each provider; a model asked by its own name keeps
// its own name.
func TestSpeedsNameTheRouterAndTheModelItPicked(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	now := time.Now()
	for i, r := range []usage.Record{
		{Provider: "fireworks-nexus", Model: "auto", Served: "accounts/fireworks/models/kimi-k2p6"},
		{Provider: "fireworks-nexus", Model: "auto", Served: "accounts/fireworks/models/glm-5p3"},
		{Provider: "fireworks-nexus", Model: "glm-5", Served: "glm-5"},
	} {
		r.Time, r.Agent, r.Status = now.Add(-time.Duration(i+1)*time.Minute), "pi", 200
		r.Input, r.Output, r.TTFT, r.Millis = 100, 500, 1000, 6000
		usage.Append(r)
	}
	b, err := json.Marshal(LedgerPage(usage.All, usage.Filter{}, 0, 10))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Speeds         []struct{ Model, Asked, Name string } `json:"speeds"`
		ProviderSpeeds []struct{ Model, Asked, Name string } `json:"provider_speeds"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"auto → accounts/fireworks/models/kimi-k2p6": "auto accounts/fireworks/models/kimi-k2p6",
		"auto → accounts/fireworks/models/glm-5p3":   "auto accounts/fireworks/models/glm-5p3",
		"glm-5": " glm-5",
	}
	for what, rows := range map[string][]struct{ Model, Asked, Name string }{"speeds": got.Speeds, "provider speeds": got.ProviderSpeeds} {
		seen := map[string]string{}
		for _, s := range rows {
			seen[s.Name] = s.Asked + " " + s.Model
		}
		if len(seen) != len(want) {
			t.Fatalf("%s: %+v", what, rows)
		}
		for name, w := range want {
			if seen[name] != w {
				t.Errorf("%s: %q is %q, want %q (all %+v)", what, name, seen[name], w, rows)
			}
		}
	}
}
