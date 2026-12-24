package gateway

import (
	"slices"

	"github.com/yetone/magpie/internal/provider"
)

// KimiFixesSampling says whether model at p is one of Kimi's whose server
// fixes temperature and top_p, so the gateway leaves both out whatever an
// agent sends (kimiLockedSampling). An agent whose config says it per model
// is told so there too (internal/agent, noTemperatureIn).
func KimiFixesSampling(p provider.Provider, model string) bool {
	if !kimiLockedSamplingModel(p.OwnModelID(model)) {
		return false
	}
	return isArk(p) || p.PluginProvider() == "kimi-work" ||
		slices.ContainsFunc([]provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic}, func(to provider.Protocol) bool { return isKimi(p, to) })
}
