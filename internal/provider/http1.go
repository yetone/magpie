package provider

// TakesHTTP1 is whether the provider may select HTTP/1.1 at its own
// endpoint: a provider the user added, a preset vendor's (cxzlw on Discord:
// uploads at DeepSeek and OpenRouter waited for each other on one HTTP/2
// connection, with no way round it) or Remote magpie. It grants no exception
// to certificate verification. A signed-in subscription keeps the protocol
// its own client speaks (codex_http1.go), a plugin makes its own requests,
// and Vertex AI has no base URL of its own (UncheckedHosts).
func (p *Provider) TakesHTTP1() bool {
	return p.Account == nil && !p.IsVertex() && hasEndpoint(*p) && !subscriptionID(p.ID)
}
