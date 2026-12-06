package provider

import "testing"

// UpstreamOrigin is what a middleware is told a try goes to (#8519): the scheme
// and host every protocol shares, and nothing a URL can hold a secret in.
func TestUpstreamOrigin(t *testing.T) {
	for _, c := range []struct {
		name string
		p    Provider
		want string
	}{
		{"one base", Provider{Chat: "https://API.Example.com/v1"}, "https://api.example.com"},
		{"userinfo, path, query, fragment", Provider{Anthropic: "https://user:pass@api.example.com/route?key=s#f"}, "https://api.example.com"},
		{"a port", Provider{Chat: "http://127.0.0.1:8080/v1"}, "http://127.0.0.1:8080"},
		{"IPv6", Provider{Chat: "http://[::1]/v1"}, "http://[::1]"},
		{"IPv6 and a port", Provider{Chat: "http://[::1]:9000/v1"}, "http://[::1]:9000"},
		{"protocols on one host", Provider{Chat: "https://api.example.com/v1", Anthropic: "https://api.example.com/anthropic"}, "https://api.example.com"},
		{"protocols on two hosts", Provider{Chat: "https://a.example.com/v1", Anthropic: "https://b.example.com"}, ""},
		{"one host, two ports", Provider{Chat: "https://api.example.com/v1", Anthropic: "https://api.example.com:8443"}, ""},
		{"not http", Provider{Chat: "ftp://api.example.com/v1"}, ""},
		{"no base", Provider{}, ""},
		{"a plugin", PluginForTest("p", "p"), ""},
	} {
		if got := c.p.UpstreamOrigin(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
