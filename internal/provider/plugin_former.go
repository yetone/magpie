package provider

// A plugin may come to list as one model what it listed before as several,
// one for each reasoning effort: agy-tui listed claude-opus-5-5-low, -medium
// and -high, and lists claude-opus-5-5 with low, medium and high as its
// variants (baranwang on X). It says which ids the model was listed by
// (plugin.Model.Former), and each of them stays the model's:
//
//   - a pick of one is a pick of the model (withFormerPicks), so the model
//     is offered where its levels were, and the hourly relist doesn't take
//     the old ids for models gone (pluginListedIDs);
//   - a routing group's member, a route's fallback or an agent's setting
//     naming one isn't taken for a model the user unchecked (unpicked);
//   - a request for one goes to an account that serves the model (its
//     plugin's list and the user's list for the account), on the model's
//     API, and reaches the plugin's fetch under that very id: the plugin
//     sends it to the variant it was.
//
// The old ids are listed nowhere: no agent, picker or editor offers them.

import (
	"maps"
	"slices"

	"github.com/yetone/magpie/internal/plugin"
)

// pluginNowID is the model pp lists now that it listed once as id
// (Model.Former), ok false when id is one it lists itself or none names.
func pluginNowID(pp plugin.Provider, id string) (string, bool) {
	now := ""
	for _, m := range pp.Models {
		if m.ID == id {
			return "", false
		}
		if now == "" && slices.Contains(m.Former, id) {
			now = m.ID
		}
	}
	return now, now != ""
}

// pluginFormer is, for each id pp's models were listed by before, the
// model that is now; nil when none says one.
func pluginFormer(pp plugin.Provider) map[string]string {
	var out map[string]string
	for _, m := range pp.Models {
		for _, id := range m.Former {
			if out == nil {
				out = map[string]string{}
			}
			if _, ok := out[id]; !ok {
				out[id] = m.ID
			}
		}
	}
	for _, m := range pp.Models {
		delete(out, m.ID) // listed itself
	}
	return out
}

// nowListedAs is the id p lists model by: for a plugin's model it listed
// once as model (Model.Former), the one it is now; else model.
func (p *Provider) nowListedAs(model string) string {
	if !p.IsPlugin() {
		return model
	}
	pp, ok := PluginOf(p.ID)
	if !ok {
		return model
	}
	if now, ok := pluginNowID(pp, model); ok {
		return now
	}
	return model
}

// withFormerPicks is a, a plugin's provider with the user's settings,
// with each pick of an id its plugin's model was listed by before as a
// pick of that model, once, in the place of the first: the provider's
// picks, the models they were picked from, and each account's.
func withFormerPicks(a Provider) Provider {
	if !a.IsPlugin() {
		return a
	}
	pp, ok := PluginOf(a.ID)
	if !ok {
		return a
	}
	was := pluginFormer(pp)
	if len(was) == 0 {
		return a
	}
	now := func(ids []string) []string {
		if !slices.ContainsFunc(ids, func(id string) bool { _, ok := was[id]; return ok }) {
			return ids
		}
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			if n, ok := was[id]; ok {
				id = n
			}
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return out
	}
	eachNow := func(m map[string][]string) map[string][]string {
		if m == nil {
			return nil
		}
		out := maps.Clone(m)
		for k, ids := range out {
			out[k] = now(ids)
		}
		return out
	}
	a.Models, a.PickedFrom = now(a.Models), now(a.PickedFrom)
	a.AccountModels, a.AccountModelsSeen, a.AccountAdded = eachNow(a.AccountModels), eachNow(a.AccountModelsSeen), eachNow(a.AccountAdded)
	a.AccountCapModels = eachNow(a.AccountCapModels)
	return a
}
