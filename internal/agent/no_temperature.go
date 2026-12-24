package agent

import (
	"slices"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// noTemperatureIn is the ids of those of ms known to take no temperature:
// the provider's own list says so (models.dev, or the list fetched from
// it), or it is a Kimi model whose server fixes it
// (gateway.KimiFixesSampling). The gateway leaves temperature out for them
// whatever an agent sends; an agent whose config has a place to say it per
// model is told there, so its own settings and requests don't name one the
// model won't take (heliar126 on X: omp's models.yml let Kimi K3.2 Flash
// have a temperature).
//
// A routing group is one only when every member is: any of them may answer,
// and the gateway leaves the temperature out for the members that refuse
// it, so the others still get the user's. A model nothing is known of isn't
// one.
func noTemperatureIn(ms []catalog.Model) map[string]bool {
	defer provider.Hold()()
	find := provider.GroupFinder()
	rejects := map[string]map[string]bool{} // by provider, its list read once
	fixed := func(p provider.Provider, model string) bool {
		of, ok := rejects[p.ID]
		if !ok {
			of = p.TemperatureRejects()
			rejects[p.ID] = of
		}
		return of[model] || gateway.KimiFixesSampling(p, model)
	}
	out := map[string]bool{}
	for _, m := range ms {
		if _, members, ok := find(m.ID); ok {
			if len(members) > 0 && !slices.ContainsFunc(members, func(x provider.Member) bool { return !fixed(x.Provider, x.Model) }) {
				out[m.ID] = true
			}
			continue
		}
		if m.Temperature != nil && !*m.Temperature {
			out[m.ID] = true
			continue
		}
		if p, model, ok := provider.Resolve(m.ID); ok && fixed(p, model) {
			out[m.ID] = true
		}
	}
	return out
}
