package provider

import "github.com/yetone/magpie/internal/plugin"

// PluginRiskNote is what magpie says before a first account of a plugin's
// provider is signed in, when the plugin's package.json declares that its
// vendor may ban one (magpie.providers.<id>.risk: true, #9171) with no
// note of its own. The window says it too (PLUGIN_RISK in riskmark.js).
const PluginRiskNote = "This plugin's author warns that its vendor may suspend or ban an account it sees used outside the vendor's own apps. Use an account you can afford to lose."

// PluginSignInRisk is what is said before signing in to the plugin
// provider magpie calls id: the note its package.json gives in
// magpie.providers.<id>.risk, PluginRiskNote for a plain true, "" when it
// declares no risk or id is no plugin's provider (plugin.ProviderRisk).
func PluginSignInRisk(id string) string {
	pp, ok := PluginOf(id)
	if !ok {
		return ""
	}
	risk, note := plugin.ProviderRisk(pp.Spec, pp.ID)
	if !risk {
		return ""
	}
	if note == "" {
		return PluginRiskNote
	}
	return note
}
