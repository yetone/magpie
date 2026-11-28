package sessions

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// A Claude model models.dev doesn't list is priced in Sessions at what
// Usage counts its calls at: Anthropic's own price, as Claude Code keeps
// it in additionalModelCostsCache, or a Mythos at its Fable's. Once
// Claude Code had priced claude-mythos-5-2, a session on it showed no
// price while Usage priced its calls (shangyuan0818 on X: "现在的
// claude-mythos-5.2 又没有价格显示了"). Another maker's model is priced
// by the catalog alone, as before.
func TestPriceOfClaudeModelAnthropicPrices(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "anthropic":{"id":"anthropic","models":{
	    "claude-fable-5-2":{"id":"claude-fable-5-2","cost":{"input":8,"output":40,"cache_read":0.2,"cache_write":10}}}},
	  "openai":{"id":"openai","models":{"gpt-5.4":{"id":"gpt-5.4","cost":{"input":2.5,"output":15}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)

	// no Claude Code: a Mythos at its Fable's price
	for _, m := range []string{"claude-mythos-5-2", "claude-mythos-5.2"} {
		if pr, ok := priceOf(settings.Load(), m); !ok || pr.Input != 8 || pr.Output != 40 {
			t.Errorf("without Claude Code, priceOf(%q) = %+v, %v; want $8/$40", m, pr, ok)
		}
	}

	// what Claude Code 2.1.311 keeps from Anthropic's bootstrap answer
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{
	  "oauthAccount":{"emailAddress":"a@example.com","accountUuid":"u-a"},
	  "additionalModelCostsCache":{
	    "claude-mythos-5-2":{"inputTokens":8,"outputTokens":40,"promptCacheWriteTokens":10,"promptCacheReadTokens":0.2},
	    "claude-mythos-5-3":{"inputTokens":12,"outputTokens":60,"promptCacheWriteTokens":15,"promptCacheReadTokens":1.2}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id      string
		in, out float64
	}{
		{"claude-mythos-5-2", 8, 40},
		{"claude-mythos-5-2[1m]", 8, 40},
		{"claude-mythos-5.2", 8, 40},
		{"Claude-Mythos-5-2", 8, 40},
		{"gone/claude-mythos-5-2", 8, 40},
		{"claude-mythos-5-3", 12, 60},
		{"claude-mythos-5-3-20261201", 12, 60},
		{"gpt-5.4", 2.5, 15},
	} {
		if pr, ok := priceOf(settings.Load(), c.id); !ok || pr.Input != c.in || pr.Output != c.out {
			t.Errorf("priceOf(%q) = %+v, %v; want $%v/$%v", c.id, pr, ok, c.in, c.out)
		}
	}
	for _, m := range []string{"claude-mythos-9", "gpt-5.9"} {
		if pr, ok := priceOf(settings.Load(), m); ok {
			t.Errorf("priceOf(%q) = %+v; want unpriced, nothing prices it", m, pr)
		}
	}
}
