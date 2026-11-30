package provider

// TakesHTTP1 is whether the provider may select HTTP/1.1 at its own
// endpoint: a provider the user added or Remote magpie. It grants no
// exception to certificate verification.
func (p Provider) TakesHTTP1() bool {
	return p.Account == nil && (p.Preset == "" || p.IsRemoteMagpie()) && !p.IsVertex() && hasEndpoint(p) && !subscriptionID(p.ID)
}
