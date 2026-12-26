package provider

import (
	"slices"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
)

// The subscriptions and official plugins, by id, whose saved model list is
// what their vendor answered and nothing else, as their code says. It is
// an allow-list: any other goes by models.dev alone, and
// TestVendorListsAreNamed fails on one trusted without being named there.
// Left out are those whose list can hold a name an organization or the
// user made: Copilot, Qoder (an enterprise's own models), WorkBuddy
// ("custom:<name>"), Claude Code and the ChatGPT API (filled in from the
// agent's own files), Devin (keeps the ids it was given), and Factory and
// MiMo (the plugin's own table with the user's config over it).
var (
	// built in: the address the list was fetched from, saved with it
	vendorLists = map[string]*string{"codex": &CodexBase, "antigravity": &codeAssistDaily}
	pluginLists = map[string]bool{
		CommandCodePlanID: true, "cursor": true, "grok": true, "kiro": true, "zcode": true, "zed": true,
	}
)

// PublicModel reports whether id, one p's model is asked for by, is
// on a public list by this very id: models.dev's for p's own catalog, for
// a subscription or a plugin models.dev's for anyone, or the vendor's own
// (vendorLists, pluginLists). An id the user typed, or gave one of p's
// models (SetModelID), isn't, in p's saved models or not, and neither is
// a listed one with a word or a path before it. Nothing is when no list
// reads. The usage count (internal/stats) sends an id only when this
// holds.
func (p *Provider) PublicModel(id string) bool {
	if p.OwnModelID(id) != id {
		return false
	}
	for _, c := range p.Catalogs() {
		if slices.ContainsFunc(catalog.ProviderShared(c), func(m catalog.Model) bool { return m.ID == id }) {
			return true
		}
	}
	switch {
	case p.IsPlugin():
		return catalog.ListsWhole(id) || p.pluginAnswered(id)
	case p.Account != nil:
		from := vendorLists[p.ID]
		return catalog.ListsWhole(id) ||
			from != nil && catalog.LiveBase(p.ID) == *from && len(catalog.LiveByIDShared(p.ID, id)) > 0
	}
	return false
}

// pluginAnswered is whether the vendor's answer, as p's plugin told it,
// has the model id. A list that fell back is the plugin's defaults with
// the user's config over them, and so may be one of an account the plugin
// can't read: with models in that config, none is taken for the vendor's.
func (p *Provider) pluginAnswered(id string) bool {
	pp := p.Account.plugin
	if !p.OfficialPlugin() || !pluginLists[pp.ID] || pp.FellBack || pp.ListError != "" ||
		!slices.ContainsFunc(pp.Models, func(m plugin.Model) bool { return m.ID == id }) {
		return false
	}
	l, err := plugin.LoadChecked()
	if err != nil {
		return false
	}
	all, _ := l.Config["provider"].(map[string]any)
	own, _ := all[pp.ID].(map[string]any)
	return own["models"] == nil
}
