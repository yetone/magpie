package provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// likeCatalog is a models.dev cache with the models Kelen_Yc's relay
// renamed (X, 12-11), each at its maker's price.
const likeCatalog = `{
  "google":{"id":"google","models":{"gemini-4-neon":{"id":"gemini-4-neon","name":"Gemini 4 Neon","cost":{"input":3,"output":15,"cache_read":0.3}}}},
  "anthropic":{"id":"anthropic","models":{"claude-opus-5-5":{"id":"claude-opus-5-5","name":"Claude Opus 5.5","cost":{"input":4,"output":20,"cache_read":0.4,"cache_write":5}}}},
  "relaycat":{"id":"relaycat","models":{"listed-cc-format":{"id":"listed-cc-format","cost":{"input":9,"output":9}}}}
}`

func writeLikeCatalog(t *testing.T) {
	t.Helper()
	priceHome(t)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(likeCatalog), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
}

// A relay's renamed model (gemini-4-neon-cc-format) no list prices is
// offered the model it is, and once the user says it is priced like it,
// its calls are counted at that model's maker's price, at the provider's
// price rate, from any provider. A price the user set, the provider's
// list and a provider's own Same as all still come first.
func TestPriceLikePricesARenamedModel(t *testing.T) {
	writeLikeCatalog(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.example/v1",
		Models: []string{"gemini-4-neon-cc-format", "claude-opus-5-5-medium-thinking", "listed-cc-format"}, Catalog: "relaycat", PriceRate: 0.5}); err != nil {
		t.Fatal(err)
	}
	const model = "gemini-4-neon-cc-format"
	if pr, ok := EffectivePrice("relay", model); ok {
		t.Fatalf("priced before it was said to be like another: %+v", pr)
	}
	for id, want := range map[string]string{model: "gemini-4-neon", "claude-opus-5-5-medium-thinking": "claude-opus-5-5"} {
		if m, ok := LikelyPricedLike(id); !ok || m.ID != want || m.Price == nil || m.Price.Input == 0 {
			t.Errorf("LikelyPricedLike(%q) = %+v %v, want %s at its price", id, m, ok, want)
		}
	}
	if m, ok := LikelyPricedLike("gemini-4-neon"); ok {
		t.Errorf("a priced model was offered another's price: %+v", m)
	}

	if err := SetPriceLike(model, "nothing-known-9"); err == nil {
		t.Error("priced like a model no maker prices")
	}
	if err := SetPriceLike(model, "Gemini-4-Neon-CC-Format"); err == nil {
		t.Error("priced like itself")
	}
	if err := SetPriceLike(model, "gemini-4-neon"); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().ModelSameAs[AnyPriceKey(model)]; got != "gemini-4-neon" {
		t.Fatalf("kept as %q", got)
	}
	for _, c := range []struct {
		pid string
		in  float64
	}{
		{"relay", 1.5}, // Gemini 4 Neon's $3, at the rate
		{"gone", 3},    // a provider removed, or a session file's
		{SessionFileProvider, 3},
	} {
		if pr, ok := EffectivePrice(c.pid, model); !ok || pr.Input != c.in {
			t.Errorf("EffectivePrice(%q) = %+v %v, want $%v in", c.pid, pr, ok, c.in)
		}
	}
	// it prices only: the model's window and levels stay its own
	if v, ok := catalog.UserSame(model); ok {
		t.Errorf("the catalog reads it as the same as %q", v)
	}

	// a model its provider's list prices is counted at that, link or not
	if err := SetPriceLike("listed-cc-format", "gemini-4-neon"); err != nil {
		t.Fatal(err)
	}
	if pr, _ := EffectivePrice("relay", "listed-cc-format"); pr.Input != 4.5 {
		t.Errorf("the link beat the provider's list: %+v", pr)
	}
	// the provider's own Same as comes first
	s := settings.Load()
	s.ModelSameAs["relay/"+model] = "claude-opus-5-5"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if pr, _ := EffectivePrice("relay", model); pr.Input != 2 {
		t.Errorf("the provider's own Same as lost to the link: %+v", pr)
	}
	// and a price the user set for it wins over both
	if err := SetModelPrice(AnyPriceKey(model), &catalog.Price{Input: 1, Output: 1}); err != nil {
		t.Fatal(err)
	}
	if pr, _ := EffectivePrice("gone", model); pr.Input != 1 {
		t.Errorf("the link beat the user's own price: %+v", pr)
	}
	// "" takes it away
	if err := SetPriceLike(model, ""); err != nil {
		t.Fatal(err)
	}
	if _, had := settings.Load().ModelSameAs[AnyPriceKey(model)]; had {
		t.Error(`"" left the link`)
	}
}
