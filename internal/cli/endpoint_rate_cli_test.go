package cli

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// magpie provider endpoint-rate gives an API of a provider a price rate of
// its own (@iXerol on X), by its name or an alias of it, and default has
// it bill at the provider's again. With no rate it lists the APIs' rates.
// An API the provider hasn't, a word that names no API, a rate that isn't
// one and --help as a value are refused, and nothing is written for them.
func TestEndpointRateCmd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DSH_HOME", "")
	if err := provider.Save(provider.Provider{ID: "router", Name: "Router", Key: "k1", Chat: "http://127.0.0.1:1/v1", Gemini: "http://127.0.0.1:1/v1beta", PriceRate: 0.8}); err != nil {
		t.Fatal(err)
	}
	rateOf := func(ep provider.Protocol) (float64, bool) {
		t.Helper()
		p, err := provider.Find("router")
		if err != nil {
			t.Fatal(err)
		}
		return p.EndpointPriceRate(ep)
	}
	if err := providerCmd([]string{"provider", "endpoint-rate", "router", "gemini", "0.5"}); err != nil {
		t.Fatal(err)
	}
	if r, own := rateOf(provider.Gemini); !own || r != 0.5 {
		t.Fatalf("gemini: %v %v", r, own)
	}
	if err := providerCmd([]string{"provider", "endpoint-rate", "router", "OpenAI", "1.2x"}); err != nil {
		t.Fatal(err)
	}
	if r, own := rateOf(provider.Chat); !own || r != 1.2 {
		t.Fatalf("chat: %v %v", r, own)
	}
	for _, args := range [][]string{{"router"}, {"router", "gemini"}} {
		if err := providerCmd(append([]string{"provider", "endpoint-rate"}, args...)); err != nil {
			t.Fatal(args, err)
		}
	}
	for _, bad := range [][]string{{"router", "gemini", "--help"}, {"router", "gemini", "lots"}, {"router", "gemini", "0"}, {"router", "gemini", "1001"},
		{"router", "anthropic", "1"}, {"router", "anthropic"}, {"router", "embeddings", "1"}, {"router", "--help"}, {"router", "gemini", "1", "extra"}, {"nobody", "gemini", "1"}, {}} {
		if err := providerCmd(append([]string{"provider", "endpoint-rate"}, bad...)); err == nil {
			t.Fatalf("%v taken", bad)
		}
	}
	if r, _ := rateOf(provider.Gemini); r != 0.5 {
		t.Fatalf("a refused value changed the rate: %v", r)
	}
	if p, _ := provider.Find("router"); len(p.EndpointPriceRates) != 2 {
		t.Fatalf("a refused value was written: %v", p.EndpointPriceRates)
	}
	if err := providerCmd([]string{"provider", "endpoint-rate", "router", "gemini", "default"}); err != nil {
		t.Fatal(err)
	}
	if r, own := rateOf(provider.Gemini); own || r != 0 {
		t.Fatalf("default, the provider's: %v %v", r, own)
	}
}
