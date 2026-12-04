package gui

import (
	"net"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// Hide accounts (app.js) hides a provider's own words beside its accounts:
// the name the user wrote for it and the addresses they gave it, which
// many write an account, a quota or a team into (canlee886 on X). What a
// preset or a sign-in names it, and a preset's own addresses, say nothing
// of the user and stay in sight: "DeepSeek", api.deepseek.com, "ChatGPT".

// presetWords are every preset's names, ids and hosts, in lower case: a
// custom provider called "OpenAI", or pointed at api.openai.com, hides
// neither, lest every "OpenAI" on the page is hidden with it.
var presetWords = sync.OnceValue(func() map[string]bool {
	m := map[string]bool{}
	for _, pr := range provider.Presets() {
		for _, w := range []string{pr.ID, pr.Name, pr.Short} {
			if w != "" {
				m[strings.ToLower(w)] = true
			}
		}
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

// numbered is a name freeName gave a second provider of a name: "DeepSeek 2"
var numbered = lazyre.New(`^(.+?) \d+$`)

// givenName says whether name is not one magpie or a preset gave: not a
// preset's name (numbered or not), and not "custom", a custom provider's
// name when it has no host to be called by.
func givenName(name string, pr *provider.PresetDef) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if m := numbered.FindStringSubmatch(n); m != nil {
		n = m[1]
	}
	if n == "" || n == "custom" || presetWords()[n] {
		return false
	}
	return pr == nil || (n != strings.ToLower(pr.Name) && n != strings.ToLower(pr.Short))
}

var customID = lazyre.New(`^custom(-\d+)?$`)

// hideWords are the words of p that Hide accounts hides: its name and id
// when the user wrote the name, and each address the user gave it that is
// no preset's, whole and by its host. A signed-in account's provider (a
// subscription, a plugin's) is named and addressed by magpie or its
// plugin, so it has none; its accounts are hidden as accounts.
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
	pr := provider.Preset(p.Preset)
	if givenName(p.Name, pr) {
		add(p.Name)
		// the id is made from the name the user wrote (provider.Slug),
		// or from its host
		if id := strings.ToLower(p.ID); !customID.MatchString(id) && !presetWords()[id] && (pr == nil || id != pr.ID) {
			add(p.ID)
		}
	}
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
		if h == "" || public[h] || presetWords()[h] || loopback(h) {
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
		add(written)
		add(h)
	}
	return out
}

// loopback is a host on this computer: localhost:11434 says nothing of
// the user, and magpie's own address is on every Gateway page.
func loopback(host string) bool {
	h := host
	if x, _, err := net.SplitHostPort(host); err == nil {
		h = x
	}
	h = strings.Trim(h, "[]")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
