package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
)

// Open Design's Kimi K3.2 Flash is at the price Kimi publishes, the one Open
// Design's router lists too (router.open-design.ai/models/kimi-k3-2-flash,
// read 2026-12-24). An ECO of it was asked about (gaubeebangeel on X), and no
// page of the vendor's names one: until one says what it is, it has no price
// at Open Design or anywhere else, not K3.2 Flash's.
func TestOpenDesignKimiFlashPrice(t *testing.T) {
	claudeHome(t)
	deepSeekListed(t, "1017")
	flash := catalog.Price{Input: 0.30, Output: 1.20, CacheRead: 0.006, CacheWrite: 0.30, CacheWrite1h: 0.60}
	for _, m := range []string{"kimi-k3.2-flash", "opendesign/kimi-k3.2-flash", "Kimi-K3.2-Flash"} {
		if pr, ok := ptrTo(openDesign()).ListPrice(m); !ok || !pr.Same(flash) {
			t.Errorf("%s: %+v %v, want %+v", m, pr, ok, flash)
		}
	}
	zed := Provider{ID: "zed", Account: &Account{plugin: &plugin.Provider{ID: "zed"}}}
	for _, p := range []Provider{openDesign(), zed, {ID: "relay", Chat: "https://relay.example/v1"}} {
		for _, m := range []string{"kimi-k3.2-flash-eco", "kimi-k3.2-flash-eco-1222", "kimi-k3-2-flash-eco"} {
			if pr, ok := p.ListPrice(m); ok {
				t.Errorf("%s %s priced %+v", p.ID, m, pr)
			}
		}
	}
}
