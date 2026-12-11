package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The Set price sheet's "Use the price of …" from the command line
// (Kelen_Yc on X): `magpie model price <model> like` lists the models a
// maker prices, the one a relay's renaming most likely is first; naming
// one counts the model at its price, its show says so, and --reset takes
// the link away as Restore default does.
func TestModelPriceLikeCmd(t *testing.T) {
	groupsHome(t)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(`{
  "google":{"id":"google","models":{"gemini-4-neon":{"id":"gemini-4-neon","name":"Gemini 4 Neon","cost":{"input":3,"output":15}}}},
  "anthropic":{"id":"anthropic","models":{"claude-opus-5-5":{"id":"claude-opus-5-5","name":"Claude Opus 5.5","cost":{"input":4,"output":20}}}}
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	const model = "gemini-4-neon-cc-format"

	out, err := said(t, func() error { return modelCmd([]string{"price", model}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "like gemini-4-neon") {
		t.Errorf("magpie model price %s: %q; want the likeliest model offered", model, out)
	}
	out, err = said(t, func() error { return modelCmd([]string{"price", model, "like"}) })
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "gemini-4-neon") || !strings.Contains(lines[0], "$3/$15") ||
		!strings.Contains(out, "claude-opus-5-5") {
		t.Errorf("magpie model price %s like: %q; want gemini-4-neon first, then every priced model", model, out)
	}

	if _, err := said(t, func() error { return modelCmd([]string{"price", model, "like", "not-a-model"}) }); err == nil {
		t.Error("a model no maker prices was taken")
	}
	out, err = said(t, func() error { return modelCmd([]string{"price", model, "like", "claude-opus-5-5"}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "claude-opus-5-5") || !strings.Contains(out, "$4/$20") {
		t.Errorf("like claude-opus-5-5: %q", out)
	}
	if got := provider.PriceLikeIn(settings.Load(), model); got != "claude-opus-5-5" {
		t.Fatalf("kept %q; want claude-opus-5-5", got)
	}
	if pr, ok := provider.EffectivePrice("a", model); !ok || pr.Input != 4 {
		t.Errorf("a/%s counted at %+v %v; want claude-opus-5-5's $4", model, pr, ok)
	}
	out, err = said(t, func() error { return modelCmd([]string{"price", model}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "$4/$20") || !strings.Contains(out, "the price of claude-opus-5-5") {
		t.Errorf("magpie model price %s once linked: %q", model, out)
	}

	out, err = said(t, func() error { return modelCmd([]string{"price", model, "--reset"}) })
	if err != nil {
		t.Fatalf("--reset: %v", err)
	}
	if !strings.Contains(out, model) {
		t.Errorf("--reset printed %q", out)
	}
	if got := provider.PriceLikeIn(settings.Load(), model); got != "" {
		t.Errorf("--reset left the link to %q", got)
	}
}
