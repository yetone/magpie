package usage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A relay key read with sub2api's peak hours (#7286) is priced in the
// ledger at the peak multiplier for a call made inside them on the
// relay's clock, and at its group rate for one outside, within one
// Pricer: the record's own time decides, whatever zone wrote it.
func TestPricerKeyPeakHours(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{"anthropic":{"id":"anthropic","models":{"sol":{"id":"sol","cost":{"input":2,"output":8}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k1", Chat: "https://relay.example/v1", TopUpRate: 1}); err != nil {
		t.Fatal(err)
	}
	// the reading as the gateway keeps it: group rate 1, at 1.5 from
	// 09:00 to 18:00 in Shanghai (01:00Z to 10:00Z)
	read := `{"relay ` + provider.KeyID("k1") + `":{"rate":1,"known":true,"at":"` + time.Now().UTC().Format(time.RFC3339) +
		`","origin":"https://relay.example","peak":{"start":"09:00","end":"18:00","rate":1.5,"zone":"Asia/Shanghai"}}}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "key-rates.json"), []byte(read), 0o600); err != nil {
		t.Fatal(err)
	}
	price := Pricer()
	for h, want := range map[int]float64{0: 2, 1: 3, 5: 3, 10: 2} {
		at := time.Date(2026, 12, 9, h, 0, 0, 0, time.UTC).In(time.FixedZone("far", -11*3600))
		pr := price(Record{Time: at, Agent: "codex", Provider: "relay", Model: "sol", ProviderKeyID: provider.KeyID("k1"), Input: 1e6, Status: 200})
		if pr == nil || pr.Cost(1e6, 0, 0, 0) != want {
			t.Errorf("at %02d:00Z: %+v, want $%v", h, pr, want)
		}
	}
}
