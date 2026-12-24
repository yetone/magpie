package provider

import (
	"cmp"

	"github.com/yetone/magpie/internal/plugin"
)

// TeleAgentRisk is what magpie says itself of a plugin that signs in to
// TeleAgent (qtwaiter on X, 12-24: "检测到您的账户存在异常行为（如反代API等），
// 已被封禁"), whose packages declare nothing. The window says it too
// (TELEAGENT_RISK in riskmark.js), on the plugins' cards before one is
// installed as well.
const TeleAgentRisk = "TeleAgent has banned an account used through a plugin, naming API proxying as the reason. Use an account you can afford to lose."

// pluginRisks are magpie's own words on a plugin's provider, by the
// plugin's id for it: they stand whatever its package declares.
var pluginRisks = map[string]string{"teleagent": TeleAgentRisk}

// riskyPackages are the plugins that sign in to one of pluginRisks'
// providers, known before one is installed (PLUGIN_OF in riskmark.js).
var riskyPackages = map[string]string{
	"opencode-teleagent-auth":    "teleagent",
	"@johorion/magpie-teleagent": "teleagent",
}

// PluginProviderRisk is whether an account of the installed plugin spec's
// provider id may be banned, and the plugin's own words on it: "" for
// magpie's (pluginRisks, else PluginRiskNote).
func PluginProviderRisk(spec, id string) (risk bool, note string) {
	if pluginRisks[id] != "" {
		return true, ""
	}
	return plugin.ProviderRisk(spec, id)
}

// PluginAddRisk is what is said once the plugin spec is added, and the
// provider it is of: magpie's words when it has some, else what its
// package declares; "" for none.
func PluginAddRisk(spec string) (id, note string) {
	if id = riskyPackages[plugin.Name(spec)]; id != "" {
		return id, pluginRisks[id]
	}
	r := plugin.PackageRisk(spec)
	if !r.Risk {
		return "", ""
	}
	if own := pluginRisks[r.RiskOf]; own != "" {
		return r.RiskOf, own
	}
	return r.RiskOf, cmp.Or(r.RiskNote, PluginRiskNote)
}

// PluginRiskNote is what magpie says before a first account of a plugin's
// provider is signed in, when the plugin's package.json declares that its
// vendor may ban one (magpie.providers.<id>.risk: true, #9171) with no
// note of its own. The window says it too (PLUGIN_RISK in riskmark.js).
const PluginRiskNote = "This plugin's author warns that its vendor may suspend or ban an account it sees used outside the vendor's own apps. Use an account you can afford to lose."

// PluginSignInRisk is what is said before signing in to the plugin
// provider magpie calls id: magpie's own words when it has some
// (pluginRisks), else the note its package.json gives in
// magpie.providers.<id>.risk, PluginRiskNote for a plain true, "" when it
// declares no risk or id is no plugin's provider (PluginProviderRisk).
func PluginSignInRisk(id string) string {
	pp, ok := PluginOf(id)
	if !ok {
		return ""
	}
	risk, note := PluginProviderRisk(pp.Spec, pp.ID)
	if !risk {
		return ""
	}
	return cmp.Or(note, pluginRisks[pp.ID], PluginRiskNote)
}
