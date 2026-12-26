package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// The Providers page shows each model's window and reply limit as the
// user set them and as they are listed. WindowsIn and ReplyLimitsIn give
// each pair from one look at the catalog, and each half is what WindowIn,
// ListedWindow and ReplyLimitIn (under s, and under no settings) give.
func TestLimitPairsAreTheSingleLooks(t *testing.T) {
	models := []catalog.Model{
		{ID: "acme-1", Context: 400_000, Output: 300_000},
		{ID: "acme-2", Context: 128_000},
		{ID: "acme-3", MaxContext: 64_000, Output: 8_000},
		{ID: "qwen-3.8-27b-128k"},
		{ID: "nothing-known"},
	}
	provs := []Provider{
		{ID: "relay"},
		{ID: "relay", Contexts: map[string]int{"acme-1": 1_000_000}},
		{ID: "relay", Contexts: map[string]int{"*": 512_000}},
		{ID: CommandCodePlanID},
	}
	sets := []settings.Settings{
		{},
		{ContextCap: 200_000},
		{ContextCap: 200_000, ContextCapAll: true, ModelOutputs: map[string]int{"relay/acme-1": 250_000, CommandCodePlanID + "/*": 500_000}},
		{ModelOutputs: map[string]int{"relay/*": 4_000}},
	}
	for _, p := range provs {
		for _, m := range models {
			for _, s := range sets {
				w, lw := p.WindowsIn(m, &s)
				if ww, wl := p.WindowIn(m, &s), ListedWindow(m); w != ww || lw != wl {
					t.Errorf("%s %v %+v: WindowsIn = %d, %d, want %d, %d", p.ID, p.Contexts, m, w, lw, ww, wl)
				}
				o, lo := p.ReplyLimitsIn(m, &s)
				if wo, wlo := p.ReplyLimitIn(m, &s), p.ReplyLimitIn(m, &settings.Settings{}); o != wo || lo != wlo {
					t.Errorf("%s %+v %v: ReplyLimitsIn = %d, %d, want %d, %d", p.ID, m, s.ModelOutputs, o, lo, wo, wlo)
				}
			}
		}
	}
}
