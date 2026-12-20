package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// cheez_ai on X: a group routed Cheapest first, or Free, then cheapest,
// orders a NewAPI relay's key by what the relay bills it, its own price
// for the model times the key's group ratio and the top-up rate, as read
// from the relay. Here the relay lists sol at ratio 0.5 ($1 in) and the
// key's group at 0.6, a relay dollar costing 0.5: $0.30 in, below the
// other member's $1, so it goes first and its row tells that price.
// Before, the relay had no price for sol at all (nothing lists it) and
// went after every priced member.
func TestCheapestFirstOrdersARelayByItsReadPrice(t *testing.T) {
	fresh(t)
	relay := provider.Provider{ID: "relay", Name: "Relay", Key: "sk-vip", Chat: "https://relay.example/v1", Models: []string{"sol"}, TopUpRate: 0.5}
	plain := provider.Provider{ID: "plain", Name: "Plain", Key: "sk-pl", Chat: "https://plain.example/v1", Models: []string{"sol"}}
	for _, p := range []provider.Provider{relay, plain} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	f := func(v float64) *float64 { return &v }
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"plain/sol": {Input: f(1), Output: f(4), CacheRead: f(0.1), CacheWrite: f(0)},
	}}); err != nil {
		t.Fatal(err)
	}
	// what readKeyRatesDue keeps of the relay's two replies
	dir := filepath.Dir(provider.Path())
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("key-rates.json", map[string]any{"relay " + strings.ToLower(provider.KeyID("sk-vip")): map[string]any{
		"rate": 0.6, "known": true, "at": "2026-12-20T00:00:00Z", "origin": "https://relay.example", "kind": "new-api"}})
	write("relay-prices.json", map[string]any{"relay": map[string]any{
		"origin": "https://relay.example", "at": "2026-12-20T00:00:00Z",
		"models": map[string]any{"sol": map[string]float64{"in": 1, "out": 4, "cache": 0.1, "write": 1.25}}}})

	cs := []candidate{
		{p: plain, model: "sol", rest: "plain#k"},
		{p: relay, model: "sol", rest: "relay#k"},
	}
	for _, routing := range []string{provider.Cheapest, provider.FreeCheapest} {
		g := provider.Provider{ID: provider.GroupPrefix + "mix", Routing: routing}
		got, wg := weigh(g, cs, "sol", provider.Chat)
		if got[0].p.ID != "relay" {
			t.Fatalf("%s: %s went first, want the relay at its read price", routing, got[0].p.ID)
		}
		b, _ := json.Marshal(weighed(got[0], g, wg, false, provider.Chat))
		var row struct {
			Price *struct {
				Input  float64 `json:"input"`
				Output float64 `json:"output"`
			} `json:"price"`
		}
		_ = json.Unmarshal(b, &row)
		if row.Price == nil || row.Price.Input < 0.3-1e-9 || row.Price.Input > 0.3+1e-9 || row.Price.Output < 1.2-1e-9 || row.Price.Output > 1.2+1e-9 {
			t.Fatalf("%s: the Routing page's row for the relay: %s", routing, b)
		}
	}
}
