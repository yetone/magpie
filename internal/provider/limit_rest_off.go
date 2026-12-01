package provider

// TakesLimitRestOff says LimitRestOff can be set for p in its editor: a
// provider the user added, and a plugin's provider, a moved built-in's
// among them. A plugin in front of a vendor whose 429 isn't a real limit
// (SenseNova's, on X) is better asked again than rested. A preset
// vendor's and a signed-in subscription's limits are the vendor's own,
// and they keep resting for them.
func (p Provider) TakesLimitRestOff() bool {
	if p.IsPlugin() {
		return true
	}
	return p.Account == nil && p.Preset == "" && hasEndpoint(p) && !subscriptionID(p.ID)
}
