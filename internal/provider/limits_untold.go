package provider

// LimitsUntold says magpie knows nothing of how p's vendor counts its
// limits: a provider the user added, or a relay's or partner's key, that
// is not a vendor magpie has a preset for given as a custom one, nor a
// plan whose windows it reads. A vendor's own API, a subscription, a
// plugin's account and another computer's magpie have rules of their own.
func (p *Provider) LimitsUntold() bool {
	if p.Account != nil || !limitsUntoldAt(p.Preset) || p.IsOpenCode() || p.DashScope() || clineKeyCard(*p) || accountPlanOf(*p) != "" {
		return false
	}
	// Fireworks' plan is on the host of its pay-as-you-go keys, and not
	// what a refusal of theirs is about
	if src, ok := planQuotaSourceOf(*p); ok && src.url != fireworksAPI {
		return false
	}
	hosts := vendorPresets()
	for _, base := range []string{p.Chat, p.Responses, p.Anthropic} {
		if h := HostOf(base); h != "" && !limitsUntoldAt(hosts[h]) {
			return false
		}
	}
	return true
}

// limitsUntoldAt is LimitsUntold of a preset ("" for a custom provider):
// a relay's or a partner's, but for those whose limits are known to be of
// the whole key. OpenRouter counts a free tier by account and marks its
// shared pools, Vercel's pass and Synthetic's plan have windows of their
// own, and Workers AI gives an account so many neurons a day.
func limitsUntoldAt(preset string) bool {
	switch preset {
	case "openrouter", "vercel", "vercel-jev", "cloudflare-jev", "synthetic", "clinepass", "opencode-go", "opencode-zen":
		return false
	}
	return relayPreset(preset)
}
