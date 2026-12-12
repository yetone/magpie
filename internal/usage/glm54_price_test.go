package usage

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// glm54Home is a home whose catalog is models.dev's entries for GLM-5.4
// and GLM-5.3 as synced 2026-12-02, the day models.dev added GLM-5.4's
// pay-as-you-go price (zhipuai, zai), with the plans' $0 entries,
// OpenRouter's z-ai/glm-5.4 and Claude Haiku 4.5 beside them.
func glm54Home(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	b, err := os.ReadFile(filepath.Join("testdata", "glm54_catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}

// presetAt is preset's provider at its region, saved with the preset's
// catalog as the Add sheet saves it.
func presetAt(t *testing.T, preset, region string) provider.Provider {
	t.Helper()
	pr := provider.Preset(preset)
	for _, r := range pr.Regions {
		if r.ID == region {
			return provider.Provider{ID: preset + "-" + region, Name: pr.Name, Preset: preset, Catalog: pr.Catalog, Key: "k",
				Chat: r.Chat, Responses: r.Responses, Anthropic: r.Anthropic}
		}
	}
	t.Fatalf("%s has no region %q", preset, region)
	return provider.Provider{}
}

// An X user: GLM-5.4's API price is out (https://docs.bigmodel.cn/cn/guide/start/pricing.md:
// ¥8 in, ¥28 out, ¥2 cache hit a million, no tiers; https://docs.z.ai/guides/overview/pricing:
// $1.4, $4.4, $0.26), so a GLM-5.4 call should cost something. A GLM
// Coding Plan's glm-5.4 is priced at pay as you go's price, as GLM-5.3
// is, never at the plan's $0; another vendor's GLM-5.4 keeps its own
// catalog's price, and another vendor's model is as it was.
func TestGLM54UsageRowPriced(t *testing.T) {
	glm54Home(t)
	zhipuai := catalog.Price{Input: 1.19516, Output: 4.18306, CacheRead: 0.29879}
	var ids []string
	for _, p := range []provider.Provider{
		presetAt(t, "zhipu", "coding"), presetAt(t, "zhipu", "api"),
		presetAt(t, "zai", "coding"), presetAt(t, "zai", "api"),
		{ID: "relay", Name: "Relay", Catalog: "openrouter", Key: "k", Chat: "https://relay.example/v1"},
		{ID: "claude-key", Name: "Claude", Catalog: "anthropic", Key: "k", Anthropic: "https://api.anthropic.com"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}

	price := Pricer()
	// noon, held: calls stamped a minute before the real now fell out of
	// Today in the day's first minute (CI at 00:01 UTC, run 48899253004)
	y, m, d := time.Now().Date()
	now := holdClock(t, time.Date(y, m, d, 12, 0, 0, 0, time.Local))
	cost := func(id, model string) (float64, bool) {
		pr := price(Record{Time: now, Agent: "claude-code", Provider: id, Model: model, Input: 1e6, Output: 1e6, CacheRead: 1e6, Status: 200})
		if pr == nil {
			return 0, false
		}
		return pr.Cost(1e6, 1e6, 1e6, 0), true
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

	want := zhipuai.Input + zhipuai.Output + zhipuai.CacheRead
	for _, id := range []string{"zhipu-coding", "zhipu-api"} {
		if got, ok := cost(id, "glm-5.4"); !ok || !near(got, want) {
			t.Errorf("%s: a million each in, out and read cost $%v (priced %v), want $%v", id, got, ok, want)
		}
	}
	// Z.ai's providers price GLM-5.4 as they price GLM-5.3
	for _, id := range []string{"zai-coding", "zai-api"} {
		got, ok := cost(id, "glm-5.4")
		sib, _ := cost(id, "glm-5.3")
		if !ok || got == 0 || !near(got, sib) {
			t.Errorf("%s: glm-5.4 $%v (priced %v), want glm-5.3's $%v", id, got, ok, sib)
		}
	}
	if got, ok := cost("relay", "z-ai/glm-5.4"); !ok || !near(got, 1.4+4.4+0.26) {
		t.Errorf("relay on OpenRouter's catalog: z-ai/glm-5.4 $%v (priced %v), want OpenRouter's $6.06", got, ok)
	}
	if got, ok := cost("claude-key", "claude-haiku-4-5"); !ok || !near(got, 1+5+0.1) {
		t.Errorf("claude-haiku-4-5 $%v (priced %v), want $6.1 as before", got, ok)
	}

	// and the Usage page's sum counts it, none left unpriced
	var sum float64
	for _, id := range ids[:4] {
		c, _ := cost(id, "glm-5.4")
		sum += c
		Append(Record{Time: now.Add(-time.Minute), Agent: "claude-code", Provider: id, Model: "glm-5.4", Input: 1e6, Output: 1e6, CacheRead: 1e6, Status: 200})
	}
	s := Summarize(Today)
	if s.Unpriced != 0 || !near(s.Cost, sum) {
		t.Fatalf("today: $%v with %d unpriced, want the four GLM-5.4 calls' $%v", s.Cost, s.Unpriced, sum)
	}
}
