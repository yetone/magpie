package gui

import (
	"net"
	"strings"
	"sync"
	"unicode"

	"github.com/yetone/magpie/internal/provider"
)

// Hide accounts (app.js) hides a provider's own words beside its accounts:
// the name the user wrote for it, and the id made from it, and the
// addresses they gave it, which many write an account, a quota, a team or
// an Azure resource into (canlee886 on X). What says only whose provider
// it is stays in sight: a name made of vendors' words alone ("DeepSeek 2",
// "Opencode" for an OpenCode Go key: chen in #help, v0.1.5692, couldn't
// tell whose plan Routing's group card showed with it blurred), a
// sign-in's name, and a preset's own addresses (api.deepseek.com).

type vendorTables struct {
	gen   uint64
	hosts map[string]bool
	words map[string]bool
}

var (
	vendorMu    sync.RWMutex
	vendorCache *vendorTables
)

// vendorsInChinese are what vendors of presets are called in Chinese: a
// provider named 火山方舟 (Volcengine Ark as the page names it) or 智谱 GLM
// says whose it is as "Zhipu GLM" does, and was hidden (0xBCD18E on X). A
// word that is a person's name too (小米, 阿里, 千帆) isn't here alone: in
// doubt a name hides. Longer ones first: 阿里云 before a word in it.
var vendorsInChinese = []string{
	"通义千问", "通義千問", "硅基流动", "矽基流動", "月之暗面", "深度求索", "阶跃星辰", "階躍星辰", "火山方舟", "火山引擎",
	"阿里云", "阿里雲", "腾讯云", "騰訊雲", "华为云", "華為雲",
	"智谱", "智譜", "千问", "千問", "通义", "通義", "百炼", "百煉", "百度千帆", "百度", "腾讯", "騰訊", "混元", "华为", "華為", "魔搭",
}

func presetURLs(pr provider.PresetDef) []string {
	out := []string{pr.Chat, pr.Responses, pr.Anthropic, pr.Decide, pr.Website, pr.KeysURL, pr.SiteHost}
	for _, r := range pr.Regions {
		out = append(out, r.Chat, r.Responses, r.Anthropic, r.Decide, r.Website, r.KeysURL, r.SiteHost)
	}
	return out
}

func addPresetVendor(pr provider.PresetDef, hosts, words map[string]bool) {
	ws := []string{pr.ID, pr.Name, pr.Short}
	for _, u := range presetURLs(pr) {
		if h := provider.HostOf(u); h != "" {
			hosts[h] = true
			ws = append(ws, h)
		}
	}
	for _, w := range ws {
		for _, t := range nameWords(w) {
			words[t] = true
		}
	}
}

// vendors returns the hosts and vendor words of every built-in and partner
// preset, rebuilt only when partner presets change (chen on Discord:
// sponsored partners such as WandAPI were masked because sync.OnceValue
// read only static built-in presets).
func vendors() *vendorTables {
	gen := provider.PartnerGen()
	vendorMu.RLock()
	if c := vendorCache; c != nil && c.gen == gen {
		vendorMu.RUnlock()
		return c
	}
	vendorMu.RUnlock()
	vendorMu.Lock()
	defer vendorMu.Unlock()
	// PartnerPresets may trigger initial loadPartners() and bump PartnerGen.
	partners := provider.PartnerPresets()
	gen = provider.PartnerGen()
	if c := vendorCache; c != nil && c.gen == gen {
		return c
	}
	hosts := map[string]bool{}
	words := map[string]bool{"custom": true}
	for _, pr := range provider.Presets() {
		addPresetVendor(pr, hosts, words)
	}
	for _, pr := range partners {
		addPresetVendor(pr, hosts, words)
	}
	c := &vendorTables{gen: gen, hosts: hosts, words: words}
	vendorCache = c
	return c
}

// presetHosts are every preset's (and partner's) hosts: a custom provider
// pointed at api.openai.com or a partner's host doesn't hide it, lest
// every occurrence on the page is hidden with it.
func presetHosts() map[string]bool { return vendors().hosts }

// vendorWords are the words every preset (and partner) is called by, from
// its id, its names and its hosts, in lower case: "opencode" and "go" of
// OpenCode Go, "azure" of Azure OpenAI, "wandapi" of WandAPI.
func vendorWords() map[string]bool { return vendors().words }

// nameWords are a name's words in lower case: its runs of letters and of
// digits, whatever stands between them ("azure-prod·eastus 2" is azure,
// prod, eastus, 2).
func nameWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// vendorsOnly says whether a word is vendors' names in Chinese and
// nothing else but words known(): 阿里云百炼, and 智谱glm, which Chinese
// writes with no space between.
func vendorsOnly(w string, known func(string) bool) bool {
	cut := false
	for _, v := range vendorsInChinese {
		if strings.Contains(w, v) {
			w, cut = strings.ReplaceAll(w, v, " "), true
		}
	}
	if !cut {
		return false
	}
	for _, left := range strings.Fields(w) {
		if !known(left) {
			return false
		}
	}
	return true
}

// usersOwn says whether a name has a word that is neither known() to be a
// vendor's nor a number.
func usersOwn(s string, known func(string) bool) bool {
	says := func(w string) bool { return known(w) || strings.TrimFunc(w, unicode.IsDigit) == "" }
	for _, w := range nameWords(s) {
		if !says(w) && !vendorsOnly(w, says) {
			return true
		}
	}
	return false
}

// ownName says whether a name or id has a word of the user's own in it:
// one that is no vendor's and no number. Such a name is hidden whole;
// one of vendors' words and numbers alone ("DeepSeek 2", "Opencode",
// "custom-2") says whose provider it is and nothing of the user.
func ownName(s string) bool {
	words := vendorWords()
	return usersOwn(s, func(w string) bool { return words[w] })
}

// hideWords are the words of p that Hide accounts hides: its name and the
// id made from it when the name has a word of the user's own, and each
// address the user gave it that is no preset's, whole and by its host. A
// signed-in account's provider (a subscription, a plugin's) is named and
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
	vt := vendors()
	var prWords map[string]bool
	public := map[string]bool{}
	if pr != nil {
		prWords = map[string]bool{}
		addPresetVendor(*pr, public, prWords)
	}
	isOwn := func(s string) bool {
		return usersOwn(s, func(w string) bool { return vt.words[w] || prWords[w] })
	}
	if isOwn(p.Name) {
		add(p.Name)
		// the id is made from the name (provider.Slug), or from a host
		if isOwn(p.ID) {
			add(p.ID)
		}
	}
	urls := []string{p.Chat, p.Responses, p.Anthropic, p.Gemini, p.Decide, p.Decisions, p.Website, p.KeysURL, p.ModelsURL, p.BalanceURL, p.MediaURL}
	urls = append(urls, p.Addresses...)
	for _, u := range urls {
		h := provider.HostOf(u)
		if h == "" || public[h] || vt.hosts[h] || loopback(h) {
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
