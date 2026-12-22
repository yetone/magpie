package usage

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// jimlee0824v2 on X: calls on SubQ's models had no cost on Usage. A call
// logged before SubQ's list prices were known is priced as it is read, at
// the reporter's own provider at SubQ's endpoint and from a session file
// that names no provider, and a price the user set stands over SubQ's.
func TestSubQCallsCosted(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	b, err := os.ReadFile(filepath.Join("..", "provider", "testdata", "modelsdev-subq-2026-12-23.json"))
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	if err := os.WriteFile(catalog.CachePath(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	if err := provider.Save(provider.Provider{ID: "subq-payg", Name: "SubQ PAYG", Chat: "https://api.subq.ai/v1", Key: "sk-test"}); err != nil {
		t.Fatal(err)
	}
	in, out, cached := 400_000, 20_000, 3_000_000
	savant := (float64(in)*0.10 + float64(out)*0.50 + float64(cached)*0.01) / 1e6
	snap := float64(in+cached) * 0.04 / 1e6
	calls := []struct {
		prov, model string
		want        float64
	}{
		{"subq-payg", "subq-savant-1.5", savant},
		{"subq-payg", "subq-snap-1.3", snap},
		{UnknownProvider, "subq-savant-1.5", savant},
	}
	now := time.Now()
	for i, c := range calls {
		Append(Record{Time: now.Add(-time.Duration(len(calls)-i) * time.Minute), Agent: "alma", Provider: c.prov, Model: c.model,
			Input: in, Output: out, CacheRead: cached, Status: 200})
	}
	check := func(when string, want []float64) {
		t.Helper()
		rows, _, _ := Ledger(Month, Filter{})
		if len(rows) != len(calls) {
			t.Fatalf("%s: rows %d", when, len(rows))
		}
		for i, c := range calls {
			r := rows[len(calls)-1-i]
			if r.Model != c.model || !r.Priced || math.Abs(r.Cost-want[i]) > 1e-9 {
				t.Errorf("%s: %s/%s priced=%v cost=%v, want %v", when, c.prov, c.model, r.Priced, r.Cost, want[i])
			}
		}
	}
	check("SubQ's list", []float64{savant, snap, savant})

	// the user's own price for 1.5 from any provider: every row read again at it
	s := settings.Load()
	s.ModelPrices = map[string]settings.ModelPrice{settings.AnyProvider + "subq-savant-1.5": settings.StatedPrice(catalog.Price{Input: 0.05, Output: 0.25, CacheRead: 0.005})}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	check("the user's price", []float64{savant / 2, snap, savant / 2})
}
