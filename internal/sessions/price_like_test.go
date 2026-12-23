package sessions

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A session's model a relay renamed (Kelen_Yc on X: gemini-4-neon-cc-format)
// is counted at the price of the model the user said it is priced like on
// the Usage page, bare or with a provider gone since.
func TestPriceOfAModelPricedLikeAnother(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{"google":{"id":"google","models":{
	    "gemini-4-neon":{"id":"gemini-4-neon","cost":{"input":3,"output":15,"cache_read":0.15}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	for _, m := range []string{"gemini-4-neon-cc-format", "gone/gemini-4-neon-cc-format"} {
		if pr, ok := priceOf(settings.Load(), m); ok {
			t.Fatalf("priceOf(%q) before: %+v", m, pr)
		}
	}
	if err := provider.SetPriceLike("Gemini-4-Neon-CC-Format", "gemini-4-neon"); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"gemini-4-neon-cc-format", "gone/gemini-4-neon-cc-format", "GEMINI-4-NEON-CC-FORMAT"} {
		if pr, ok := priceOf(settings.Load(), m); !ok || pr.Input != 3 || pr.Output != 15 {
			t.Errorf("priceOf(%q) = %+v, %v; want Gemini 4 Neon's $3/$15", m, pr, ok)
		}
	}
}

// Kelen_Yc on X: Sessions marked hy4 unpriced while /api/model-price
// returned its maker price (and hid the price-link row), because sessions'
// makers() only checked a short prefix list while Usage and /api/model-price
// read provider.MakerPrice. Any model MakerPrice prices (Tencent's hy4,
// Xiaomi's mimo, StepFun, etc.) is now priced identically in Sessions, while
// an unpriced renamed id (hy4std) stays unpriced until linked.
func TestPriceOfMakerCatalogModels(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "tencent":{"id":"tencent","models":{
	    "hy4":{"id":"hy4","canonical_model_id":"tencent/hy4","cost":{"input":0.834,"output":2.501,"cache_read":0.042}}}},
	  "xiaomi":{"id":"xiaomi","models":{
	    "mimo-v2-pro":{"id":"mimo-v2-pro","canonical_model_id":"xiaomi/mimo-v2-pro","cost":{"input":0.435,"output":1.74}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)

	for _, c := range []struct {
		model   string
		in, out float64
	}{
		{"hy4", 0.834, 2.501},
		{"HY4", 0.834, 2.501},
		{"workbuddy/hy4", 0.834, 2.501},
		{"gone/hy4", 0.834, 2.501},
		{"mimo-v2-pro", 0.435, 1.74},
	} {
		if pr, ok := priceOf(settings.Load(), c.model); !ok || pr.Input != c.in || pr.Output != c.out {
			t.Errorf("priceOf(%q) = %+v, %v; want $%v/$%v", c.model, pr, ok, c.in, c.out)
		}
	}
	if pr, ok := priceOf(settings.Load(), "hy4std"); ok {
		t.Errorf("priceOf(hy4std) = %+v; want unpriced until linked", pr)
	}
}

// A dated DeepSeek snapshot nothing lists is counted at DeepSeek's price for
// the model, in DeepSeek's hours (gaubeebangeel on X), and at the model the
// user said it is priced like when they said one.
func TestPriceOfADatedDeepSeek(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{"deepseek":{"id":"deepseek","models":{
	    "deepseek-v4.1-flash":{"id":"deepseek-v4.1-flash","cost":{"input":0.15,"output":0.6}},
	    "deepseek-v4-pro":{"id":"deepseek-v4-pro","cost":{"input":0.66,"output":1.98}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	for _, m := range []string{"deepseek-v4.1-flash-1214", "gone/deepseek-v4.1-flash-1214", "deepseek-v4.1-flash-20261214"} {
		if pr, ok := priceOf(settings.Load(), m); !ok || pr.Input != 0.15 || pr.Output != 0.6 {
			t.Errorf("priceOf(%q) = %+v, %v; want DeepSeek's $0.15/$0.6", m, pr, ok)
		}
	}
	if pr, _ := priceOf(settings.Load(), "deepseek-v4.1-flash-1214"); pr.Peak != catalog.PeakDeepSeek {
		t.Errorf("peak %q, want DeepSeek's", pr.Peak)
	}
	if pr, ok := priceOf(settings.Load(), "deepseek-v4.1-flash-0000"); ok {
		t.Errorf("-0000 priced %+v", pr)
	}
	if err := provider.SetPriceLike("deepseek-v4.1-flash-1214", "deepseek-v4-pro"); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"deepseek-v4.1-flash-1214", "gone/deepseek-v4.1-flash-1214"} {
		if pr, ok := priceOf(settings.Load(), m); !ok || pr.Input != 0.66 {
			t.Errorf("priceOf(%q) = %+v, %v; want the V4 Pro the user said it is priced like", m, pr, ok)
		}
	}
}
