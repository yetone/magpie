package provider

// TakesStreamOff says StreamOff can be set for p: a provider of an API
// key, a preset vendor's or one the user added, as for PassErrors. A
// signed-in account and a plugin's provider are asked as their own
// clients ask them.
func (p *Provider) TakesStreamOff() bool {
	return p.TakesPassErrors()
}

// AsksWhole says the gateway asks p for every reply whole, never streamed
// (StreamOff).
func (p *Provider) AsksWhole() bool {
	return p.StreamOff && p.TakesStreamOff()
}

// AsksStreamOnly says the gateway asks p streamed even when the client
// asked for one whole body, gathering the stream back into JSON for the
// client (StreamOnly, #10980).
func (p *Provider) AsksStreamOnly() bool {
	return p.StreamOnly && !p.StreamOff && p.TakesStreamOff()
}
