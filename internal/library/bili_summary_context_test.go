package library

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

func biliSummaryContextSandbox(t *testing.T) string {
	t.Helper()
	h := sandbox(t)
	p := filepath.Join(h, "billion-context.json")
	t.Setenv("BILI_CONFIG_FILE", p)
	if err := provider.Save(provider.Provider{
		ID: "summary-fixture", Name: "Summary fixture", Chat: "http://127.0.0.1:1/v1", Key: "fixture-key",
		Models:   []string{"deepseek-v4.1-flash", "unknown-summary-fixture"},
		Contexts: map[string]int{"deepseek-v4.1-flash": 1_000_000},
	}); err != nil {
		t.Fatal(err)
	}
	return p
}

// A summary target needs the same known window as the gateway's model, not
// billion-context's 128K fallback (#8110). An explicit value stays the user's.
func TestBiliSummaryModelKeepsKnownContext(t *testing.T) {
	for _, c := range []struct {
		name, model string
		entry       map[string]any
		recipe      bool
		want        int
		window      bool
	}{
		{name: "new recipe", model: "deepseek-v4.1-flash", want: 1_000_000, window: true},
		{name: "new model", model: "deepseek-v4.1-flash", recipe: true, want: 1_000_000, window: true},
		{name: "existing empty model", model: "deepseek-v4.1-flash", recipe: true, entry: map[string]any{}, want: 1_000_000, window: true},
		{name: "existing model options", model: "deepseek-v4.1-flash", recipe: true, entry: map[string]any{"maxTokens": 8192, "temperature": 0.2}, want: 1_000_000, window: true},
		{name: "explicit window", model: "deepseek-v4.1-flash", recipe: true, entry: map[string]any{"contextWindow": 64000, "maxTokens": 4096}, want: 64000, window: true},
		{name: "explicit zero", model: "deepseek-v4.1-flash", recipe: true, entry: map[string]any{"contextWindow": 0}, window: true},
		{name: "unknown window", model: "unknown-summary-fixture", recipe: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := biliSummaryContextSandbox(t)
			ref := "summary-fixture/" + c.model
			root := map[string]any{"retained": true}
			if c.recipe {
				models := map[string]any{"old-model": map[string]any{"contextWindow": 32000}}
				if c.entry != nil {
					models[ref] = c.entry
				}
				root["providers"] = map[string]any{"magpie": map[string]any{
					"baseUrl": biliGatewayURL(), "api": "openai", "credentialRef": "magpie", "models": models,
				}}
			}
			data, err := json.Marshal(root)
			if err != nil {
				t.Fatal(err)
			}
			write(t, p, string(data))
			on := true
			if _, _, err := setBiliSettings(p, BiliChange{Model: &ref, Summary: &on}); err != nil {
				t.Fatal(err)
			}
			r := biliJSON(t, p)
			entry := r.Get("providers.magpie.models." + gjson.Escape(ref))
			got := entry.Get("contextWindow")
			if got.Exists() != c.window || got.Int() != int64(c.want) {
				t.Errorf("summary model contextWindow = %s, exists %t; want %d, exists %t", got.Raw, got.Exists(), c.want, c.window)
			}
			for k, want := range c.entry {
				if got := entry.Get(k).Value(); got != want {
					// JSON numbers are float64 when read back.
					if n, ok := want.(int); ok && got == float64(n) {
						continue
					}
					t.Errorf("user model option %s = %v, want %v", k, got, want)
				}
			}
			if !r.Get("retained").Bool() || !r.Get("compress.externalSummary.enabled").Bool() || r.Get("compress.externalSummary.targets.0").String() != "magpie/"+ref {
				t.Errorf("summary target or unrelated setting lost: %s", r.Raw)
			}
			if c.recipe && r.Get("providers.magpie.models.old-model.contextWindow").Int() != 32000 {
				t.Error("another model's window changed")
			}
		})
	}
}

func TestBiliSummarySwitchKeepsOwnRecipeContext(t *testing.T) {
	p := biliSummaryContextSandbox(t)
	write(t, p, `{"providers":{"mine":{"baseUrl":"http://127.0.0.1:1/v1","api":"openai","models":{"summary":{"contextWindow":77777}}}}}`)
	model := "summary-fixture/deepseek-v4.1-flash"
	if _, _, err := setBiliSettings(p, BiliChange{Model: &model}); err != nil {
		t.Fatal(err)
	}
	target := "mine/summary"
	if _, _, err := setBiliSettings(p, BiliChange{Target: &target}); err != nil {
		t.Fatal(err)
	}
	r := biliJSON(t, p)
	if r.Get("compress.externalSummary.targets.0").String() != target || r.Get("compress.externalSummary.targets.1").String() != "magpie/"+model {
		t.Errorf("summary fallback targets changed: %s", r.Raw)
	}
	if r.Get("providers.mine.models.summary.contextWindow").Int() != 77777 {
		t.Error("switching targets overwrote the user's recipe")
	}
	if r.Get("providers.magpie.models."+gjson.Escape(model)+".contextWindow").Int() != 1_000_000 {
		t.Error("switching targets lost the gateway model's known window")
	}
}

// A summary model magpie added before #8110 is an empty {} in its recipe;
// any later save of the settings gives it the known window, and leaves
// a window there, a model of unknown window and another recipe alone
func TestBiliSummaryOlderModelsGetTheirWindow(t *testing.T) {
	p := biliSummaryContextSandbox(t)
	old := "summary-fixture/deepseek-v4.1-flash"
	write(t, p, `{"providers":{"magpie":{"baseUrl":"`+biliGatewayURL()+`","api":"openai","credentialRef":"magpie","models":{`+
		`"`+old+`":{},"summary-fixture/unknown-summary-fixture":{},"kept/model":{"contextWindow":64000}}},`+
		`"mine":{"baseUrl":"http://127.0.0.1:1/v1","api":"openai","models":{"`+old+`":{}}}},`+
		`"compress":{"externalSummary":{"enabled":true,"targets":["magpie/`+old+`"]}}}`)
	on := true
	if _, _, err := setBiliSettings(p, BiliChange{Nudge: &on}); err != nil {
		t.Fatal(err)
	}
	r := biliJSON(t, p)
	models := "providers.magpie.models."
	if got := r.Get(models + gjson.Escape(old) + ".contextWindow").Int(); got != 1_000_000 {
		t.Errorf("an older summary model's window = %d, want 1000000: %s", got, r.Raw)
	}
	if got := r.Get(models + gjson.Escape("summary-fixture/unknown-summary-fixture")); got.Get("contextWindow").Exists() {
		t.Errorf("a model of unknown window was given one: %s", got.Raw)
	}
	if got := r.Get(models + gjson.Escape("kept/model") + ".contextWindow").Int(); got != 64000 {
		t.Errorf("a window there changed: %d", got)
	}
	if got := r.Get("providers.mine.models." + gjson.Escape(old)); got.Get("contextWindow").Exists() {
		t.Errorf("the user's own recipe changed: %s", got.Raw)
	}
	if !r.Get("compress.requireNudge").Bool() {
		t.Errorf("the setting saved was lost: %s", r.Raw)
	}
}
