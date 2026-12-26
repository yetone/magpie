package provider

import "slices"

// SendsTo is where p's requests go, one base URL for each host of its
// APIs: what `magpie doctor` tries a connection to. A plugin's provider has
// none here (its plugin:// base is a name for the plugin, which alone knows
// where it sends), nor does one with no http(s) base of its own. Its other
// addresses (Addresses) aren't among them: a request goes to those in the
// place of these, as Via tells netproxy.
func (p *Provider) SendsTo() []string {
	var out []string
	add := func(u string) {
		o := OriginOf(u)
		if o != "" && !slices.ContainsFunc(out, func(have string) bool { return OriginOf(have) == o }) {
			out = append(out, u)
		}
	}
	for _, proto := range p.Speaks() {
		add(p.Base(proto))
	}
	add(p.Decide)
	add(p.Decisions)
	add(p.MediaURL)
	return out
}

// OriginOf is u's scheme, host and port alone, with no login, path or query
// of it: what may be shown of an address whose path or login can let one
// in. "" when u isn't an http(s) URL.
func OriginOf(u string) string { return urlOrigin(u) }
