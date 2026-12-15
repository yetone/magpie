package usage

import (
	"os"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// StudyingPython on X: a model no list prices, counted at a known model's
// price from Usage's Set price… (provider.SetPriceLike), still showed its
// requests unpriced under Usage → Requests. The request index was named
// by the prices the user typed, not by the models they linked, so it kept
// the rows it had built before the link. A link made, changed or taken
// away prices every past request again, at the linked model's whole price:
// cache read and cache write included. The provider editor's Same as is
// kept in the same map and prices the same way.
func TestRequestPagePricesALinkedModel(t *testing.T) {
	pageHome(t)
	os.WriteFile(catalog.CachePath(), []byte(`{"openai":{"id":"openai","models":{
		"m":{"id":"m","cost":{"input":2,"output":8,"cache_read":0.5,"cache_write":2.5}},
		"m2":{"id":"m2","cost":{"input":1,"output":4,"cache_read":0.1,"cache_write":1.25}}}}}`), 0o600)
	catalog.Reset()
	const M = 1000000
	Append(Record{Agent: "codex", Provider: "relay", Model: "m-cc-format", Input: M, Output: M, CacheRead: M, CacheWrite: M, Status: 200})
	Append(Record{Agent: "codex", Provider: "relay", Model: "m-other", Input: M, Output: M, CacheRead: M, Status: 200})
	costs := func() map[string]float64 {
		t.Helper()
		out := map[string]float64{}
		for _, r := range QueryPage(All, Filter{}, 0, 100).Rows {
			if r.Priced {
				out[r.Model] = r.Cost
			}
		}
		return out
	}
	if got := costs(); len(got) != 0 {
		t.Fatalf("priced before any link: %v", got)
	}
	if err := provider.SetPriceLike("m-cc-format", "m"); err != nil {
		t.Fatal(err)
	}
	// 2 input + 8 output + 0.5 cache read + 2.5 cache write
	if got := costs(); got["m-cc-format"] != 13 || len(got) != 1 {
		t.Fatalf("linked to m: %v, want m-cc-format at 13 (its cache read and write at m's price)", got)
	}
	if err := provider.SetPriceLike("m-cc-format", "m2"); err != nil {
		t.Fatal(err)
	}
	if got := costs(); got["m-cc-format"] != 6.35 {
		t.Fatalf("linked to m2 instead: %v, want 6.35", got)
	}
	// the provider editor's Same as, at that provider
	s := settings.Load()
	s.ModelSameAs["relay/m-other"] = "m"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if got := costs(); got["m-other"] != 10.5 {
		t.Fatalf("m-other the same as m: %v, want 10.5", got)
	}
	if err := provider.SetPriceLike("m-cc-format", ""); err != nil {
		t.Fatal(err)
	}
	if got := costs(); len(got) != 1 || got["m-other"] != 10.5 {
		t.Fatalf("link taken away: %v, want m-cc-format unpriced again", got)
	}
}
