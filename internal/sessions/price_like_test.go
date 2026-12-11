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
