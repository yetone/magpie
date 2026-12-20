package gui

import (
	"net"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/provider"
)

// Hide accounts (app.js) hides the addresses the user gave a provider
// beside its accounts (canlee886 on X: a custom relay's base URL stayed in
// sight). A preset's own addresses say nothing of the user and stay in
// sight: api.deepseek.com. A provider's name is never hidden, the one the
// user wrote included: without it a screenshot can't tell whose plan a
// row is (chen in #help, v0.1.5692: Routing's group card blurred
// "Opencode"); an address or an account written into it is still hidden
// as one.

// presetHosts are every preset's hosts: a custom provider pointed at
// api.openai.com doesn't hide it, lest every "api.openai.com" on the page
// is hidden with it.
var presetHosts = sync.OnceValue(func() map[string]bool {
	m := map[string]bool{}
	for _, pr := range provider.Presets() {
		for _, u := range presetURLs(pr) {
			if h := provider.HostOf(u); h != "" {
				m[h] = true
			}
		}
	}
	return m
})

func presetURLs(pr provider.PresetDef) []string {
	out := []string{pr.Chat, pr.Responses, pr.Anthropic, pr.Decide, pr.Website, pr.KeysURL}
	for _, r := range pr.Regions {
		out = append(out, r.Chat, r.Responses, r.Anthropic)
	}
	return out
}

// hideWords are the words of p that Hide accounts hides: each address the
// user gave it that is no preset's, whole and by its host, never its name.
// A signed-in account's provider (a subscription, a plugin's) is
// addressed by magpie or its plugin, so it has none; its accounts are
// hidden as accounts.
func hideWords(p provider.Provider) []string {
	if p.Account != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(w string) {
		w = strings.TrimSpace(w)
		if w != "" && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	// a host alone is hidden when it is an address: a bare word (a Docker
	// service's "new-api" in http://new-api/v1, or "opencode" in
	// http://opencode/v1) is also the name of a provider, a model or a
	// plugin somewhere on the page (chen in #help: Routing's headings).
	// Its whole URL, and a host:port, are still hidden.
	addHost := func(h string) {
		if strings.ContainsAny(h, ".:[") {
			add(h)
		}
	}
	pr := provider.Preset(p.Preset)
	public := map[string]bool{}
	if pr != nil {
		for _, u := range presetURLs(*pr) {
			public[provider.HostOf(u)] = true
		}
	}
	urls := []string{p.Chat, p.Responses, p.Anthropic, p.Gemini, p.Decide, p.Website, p.KeysURL, p.ModelsURL, p.BalanceURL, p.MediaURL}
	urls = append(urls, p.Addresses...)
	for _, u := range urls {
		h := provider.HostOf(u)
		if h == "" || public[h] || presetHosts()[h] || loopback(h) {
			continue
		}
		add(strings.TrimRight(strings.TrimSpace(u), "/"))
		// the host as written, and as Host() shows it, in lower case
		written := strings.TrimSpace(u)
		if i := strings.Index(written, "://"); i >= 0 {
			written = written[i+3:]
		}
		if i := strings.IndexAny(written, "/?#"); i >= 0 {
			written = written[:i]
		}
		addHost(written)
		addHost(h)
	}
	return out
}

// loopback is a host on this computer: localhost:11434 says nothing of
// the user, and magpie's own address is on every Gateway page.
func loopback(host string) bool {
	h := host
	// a host with no colon has no port to take off, and SplitHostPort's
	// error for it was allocations for each address of each provider
	// of every Providers refresh
	if strings.IndexByte(host, ':') >= 0 {
		if x, _, err := net.SplitHostPort(host); err == nil {
			h = x
		}
	}
	h = strings.Trim(h, "[]")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if !mayBeIP(h) {
		return false
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// mayBeIP says h could be an IP address as ParseIP reads one: an IPv6
// one has a colon, an IPv4 one is digits and dots alone. A name
// ("relay.example") is neither, and ParseIP's error for it was four
// allocations.
func mayBeIP(h string) bool {
	if strings.IndexByte(h, ':') >= 0 {
		return true
	}
	for i := 0; i < len(h); i++ {
		if c := h[i]; c != '.' && (c < '0' || c > '9') {
			return false
		}
	}
	return h != ""
}
