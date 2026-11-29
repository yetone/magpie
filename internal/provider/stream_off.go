package provider

// TakesStreamOff says StreamOff can be set for p: a provider of an API
// key, a preset vendor's or one the user added, as for PassErrors. A
// signed-in account and a plugin's provider are asked as their own
// clients ask them.
func (p Provider) TakesStreamOff() bool {
	return p.TakesPassErrors()
}

// AsksWhole says the gateway asks p for every reply whole, never streamed
// (StreamOff).
func (p Provider) AsksWhole() bool {
	return p.StreamOff && p.TakesStreamOff()
}
