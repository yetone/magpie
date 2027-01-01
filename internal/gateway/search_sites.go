package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
	"golang.org/x/net/idna"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// The sites a client holds its web search to: allowed_domains and
// blocked_domains of Anthropic's web_search tool, filters of OpenAI's,
// excludeDomains of Google's. A request relayed on the client's own API
// carries them as sent. One translated lost them, and the whole web was
// searched: a page the client had shut out was read by the model all the
// same. They are kept on the Request now (SearchAllowed, SearchBlocked),
// told the upstream in its own documented fields where it has some
// (siteShapeOf), and where it has none it isn't asked to search: magpie
// searches for it and hands on the pages of those sites alone (pagesIn),
// or, with nothing to search with, nobody does.

// siteShape is how an upstream is told the sites its web search is held to.
type siteShape int

const (
	sitesUntold     siteShape = iota // no field for them is documented
	sitesOpenAI                      // filters: allowed_domains and blocked_domains
	sitesXAI                         // filters: allowed_domains or excluded_domains
	sitesAnthropic                   // allowed_domains or blocked_domains, on the tool
	sitesBoth                        // both of them on the tool: another magpie's
	sitesOpenRouter                  // include_domains and exclude_domains, on the web plugin
)

// The most sites OpenAI's filters and xAI's take, a list.
const (
	openAISitesMost = 100
	xaiSitesMost    = 5
)

// siteShapeOf is the shape p's web search takes sites in, on proto for
// model: its vendor's documented one, by the address for a vendor's own API
// and by the model's family for a relay of it. DeepSeek's, Zhipu's, Z.ai's
// and Ark's web_search document none, nor does Google's googleSearch, and
// what Copilot or a plugin does with them isn't known: sitesUntold. Kiro's
// plugin and agy's read Anthropic's fields themselves.
func siteShapeOf(p provider.Provider, proto provider.Protocol, model string) siteShape {
	if p.IsRemoteMagpie() {
		switch proto {
		case provider.Anthropic:
			return sitesBoth
		case provider.Responses:
			return sitesOpenAI
		}
		return sitesUntold
	}
	if p.Account != nil {
		by := p.ID
		if p.IsPlugin() {
			by = p.PluginProvider()
		}
		switch {
		case proto == provider.Responses && p.Account.Agent == "codex":
			return sitesOpenAI
		case proto == provider.Responses && (p.ID == "grok" || by == "grok"):
			return sitesXAI
		case proto == provider.Anthropic && p.IsPlugin() && by == "kiro":
			return sitesAnthropic
		}
		return sitesUntold
	}
	host := provider.HostOf(p.Base(proto))
	model = provider.UpstreamName(p, model) // what the relay is asked for
	switch proto {
	case provider.Responses:
		switch {
		case host == "api.openai.com":
			return sitesOpenAI
		case host == "api.x.ai" || grokModel(model):
			return sitesXAI
		case openAINamed(model):
			return sitesOpenAI
		}
	case provider.Anthropic:
		if host == "api.anthropic.com" || provider.ClaudeModel(model) {
			return sitesAnthropic
		}
	case provider.Chat:
		if host == "openrouter.ai" {
			return sitesOpenRouter
		}
	}
	return sitesUntold
}

// openAINamed is whether model is one of OpenAI's hosted ones by its name,
// after any vendor prefix: a GPT, a Codex or an o-series model. gpt-oss is
// served by others, whose search is their own.
func openAINamed(model string) bool {
	m := strings.ToLower(model[strings.LastIndex(model, "/")+1:])
	return strings.HasPrefix(m, "gpt-") && !strings.HasPrefix(m, "gpt-oss") || strings.HasPrefix(m, "codex") ||
		len(m) > 1 && m[0] == 'o' && m[1] >= '0' && m[1] <= '9'
}

// sitesTold is the sites req's web search is held to as shape tells them:
// the allowed ones and the blocked ones, ok false when it can't say them
// all. A list an upstream takes alone stands for both only when it means
// the same (oneList).
func sitesTold(shape siteShape, req *Request) (allowed, blocked []string, ok bool) {
	allowed, blocked = req.SearchAllowed, req.SearchBlocked
	if shape == sitesUntold || slices.Contains(allowed, "") {
		return nil, nil, false
	}
	pathed := slices.ContainsFunc(allowed, hasPath) || slices.ContainsFunc(blocked, hasPath)
	most := 0
	switch shape {
	case sitesOpenAI:
		most = openAISitesMost
	case sitesXAI:
		most = xaiSitesMost
	}
	if shape != sitesAnthropic && shape != sitesBoth && pathed {
		return nil, nil, false // these take a domain alone
	}
	if shape == sitesXAI || shape == sitesAnthropic {
		if allowed, blocked, ok = oneList(allowed, blocked); !ok {
			return nil, nil, false
		}
	}
	if most > 0 && (len(allowed) > most || len(blocked) > most) {
		return nil, nil, false
	}
	return allowed, blocked, true
}

func hasPath(site string) bool { return strings.Contains(site, "/") }

// sitesTaken is whether p, asked on proto, can be told every site req's web
// search is held to.
func sitesTaken(p provider.Provider, proto provider.Protocol, model string, req *Request) bool {
	_, _, ok := sitesTold(siteShapeOf(p, proto, model), req)
	return ok
}

// hostedSearch is whether the body built for r asks its upstream to search
// the web: never when the client held the search to some sites and the
// upstream can't be told them, whoever builds it.
func (r *Request) hostedSearch() bool {
	if !r.WebSearch || !r.WebSearchScoped {
		return r.WebSearch
	}
	_, _, ok := sitesTold(r.siteShape, r)
	return ok
}

// withSites adds to a web search tool of the body (OpenRouter's web plugin,
// on Chat) the sites r's search is held to, in the upstream's shape.
func (r *Request) withSites(tool map[string]any) map[string]any {
	if !r.WebSearchScoped {
		return tool
	}
	allowed, blocked, ok := sitesTold(r.siteShape, r)
	if !ok {
		return tool // not built: hostedSearch
	}
	on, allow, block := tool, "allowed_domains", "blocked_domains"
	switch r.siteShape {
	case sitesOpenAI, sitesXAI:
		on = map[string]any{}
		tool["filters"] = on
		if r.siteShape == sitesXAI {
			block = "excluded_domains"
		}
	case sitesOpenRouter:
		// Exa's search holds both lists; a model's own, which OpenRouter
		// uses where there is one, leaves the blocked ones out unsaid
		tool["engine"] = "exa"
		allow, block = "include_domains", "exclude_domains"
	}
	if len(allowed) > 0 {
		on[allow] = allowed
	}
	if len(blocked) > 0 {
		on[block] = blocked
	}
	return tool
}

// holdSearch adds the sites a client's web search tool names to r's. One to
// leave out that can't be read, or a list to search with none in it that
// can, isn't a limit to pass over in silence: sitesRefused.
func (r *Request) holdSearch(allowed, blocked []string) {
	if allowed = namedSites(allowed); len(allowed) > 0 {
		r.WebSearchScoped = true
		var bad string
		if r.SearchAllowed, bad = readSites(r.SearchAllowed, allowed); len(r.SearchAllowed) == 0 {
			r.SearchAllowed, r.sitesMisread = []string{""}, bad // no page is on it
		}
	}
	if blocked = namedSites(blocked); len(blocked) > 0 {
		r.WebSearchScoped = true
		var bad string
		if r.SearchBlocked, bad = readSites(r.SearchBlocked, blocked); bad != "" {
			r.sitesMisread = bad
		}
	}
}

// sitesRefused is what a client whose web search is held to something that
// is no site is told, "" when every site it named can be read.
func (r *Request) sitesRefused() string {
	if r.sitesMisread == "" {
		return ""
	}
	return fmt.Sprintf("web search: %q is no site to search or to leave out; name one as example.com or example.com/path", clipText(r.sitesMisread, 100))
}

// openSearch forgets the sites r's web search is held to.
func (r *Request) openSearch() {
	r.WebSearchScoped, r.SearchAllowed, r.SearchBlocked = false, nil, nil
}

// The names a web search tool's sites go by: Anthropic's and OpenAI's,
// xAI's, OpenRouter's and Exa's, Zhipu's, Google's.
var (
	allowedNames = []string{"allowed_domains", "include_domains", "search_domain_filter"}
	blockedNames = []string{"blocked_domains", "excluded_domains", "exclude_domains", "excludeDomains"}
)

// holdSearchRaw is holdSearch of a tool as sent, where its API's own types
// don't name the sites: read from the tool, or from its filters, web_search
// or parameters. A list that is no list of names is one nothing is in.
func (r *Request) holdSearchRaw(tool gjson.Result) {
	if !tool.IsObject() {
		return
	}
	for _, in := range []gjson.Result{tool, tool.Get("filters"), tool.Get("web_search"), tool.Get("web_search.filters"), tool.Get("parameters")} {
		if !in.IsObject() {
			continue
		}
		for _, name := range allowedNames {
			// Perplexity's search_domain_filter leaves out what "-" leads
			allowed, blocked := sitesSaid(in.Get(name)), []string(nil)
			if name == "search_domain_filter" {
				for _, s := range allowed {
					if out, ok := strings.CutPrefix(s, "-"); ok {
						blocked = append(blocked, out)
					}
				}
				allowed = slices.DeleteFunc(allowed, func(s string) bool { return strings.HasPrefix(s, "-") })
			}
			r.holdSearch(allowed, blocked)
		}
		for _, name := range blockedNames {
			r.holdSearch(nil, sitesSaid(in.Get(name)))
		}
	}
}

func sitesSaid(v gjson.Result) []string {
	switch {
	case !v.Exists() || v.Type == gjson.Null:
		return nil
	case v.IsArray():
		var out []string
		for _, e := range v.Array() {
			out = append(out, strings.TrimSpace(e.String()))
		}
		return namedSites(out)
	}
	return namedSites([]string{v.String()})
}

// namedSites is each site named in said, several in one string apart, the
// blank ones left out.
func namedSites(said []string) []string {
	var out []string
	for _, s := range said {
		out = append(out, strings.FieldsFunc(s, func(c rune) bool { return c <= ' ' || c == ',' || c == ';' })...)
	}
	return out
}

// holdGoogleSearch is holdSearchRaw of one of a Gemini request's tools.
func (r *Request) holdGoogleSearch(tool map[string]json.RawMessage) {
	for k := range googleSearchTools {
		if v := tool[k]; len(v) > 0 {
			r.holdSearchRaw(gjson.ParseBytes(v))
		}
	}
}

// readSites adds to kept the sites named in said, each once: its host in
// lower case and punycode, and the path after it if any. A scheme, a port, a
// leading "*." and what follows "?" or "#" are dropped. bad is one that
// can't be read as a site.
func readSites(kept, said []string) (out []string, bad string) {
	seen := make(map[string]bool, len(kept)+len(said))
	out = make([]string, 0, len(kept)+len(said))
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range kept {
		add(s)
	}
	for _, s := range said {
		site := readSite(s)
		if site == "" && bad == "" {
			bad = s
		}
		add(site)
	}
	return out, bad
}

func readSite(s string) string {
	s = strings.TrimPrefix(strings.Trim(s, "\"'`<>"), "site:")
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	host, rest, _ := strings.Cut(s, "/")
	if i := strings.LastIndexByte(host, ':'); i >= 0 && strings.Trim(host[i+1:], "0123456789") == "" {
		host = host[:i]
	}
	host = siteHost(strings.TrimPrefix(host, "*."))
	if host == "" {
		return ""
	}
	if rest = strings.TrimRight(rest, "/"); rest != "" {
		return host + "/" + rest
	}
	return host
}

// siteHost is a host's name as it is compared: lower case, punycode, no
// dot at its end; "" for what is no host's name.
func siteHost(h string) string {
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	for i := 0; i < len(h); i++ {
		if h[i] >= 0x80 {
			a, err := idna.Lookup.ToASCII(h)
			if err != nil {
				return ""
			}
			h = a
			break
		}
	}
	if h == "" || len(h) > 253 {
		return ""
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" {
			return ""
		}
		for i := 0; i < len(label); i++ {
			if c := label[i]; (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' {
				return ""
			}
		}
	}
	return h
}

// siteSet is sites by their host: the paths named under it, "" for all of it.
type siteSet map[string][]string

func setOfSites(sites []string) siteSet {
	out := make(siteSet, len(sites))
	for _, s := range sites {
		host, rest, _ := strings.Cut(s, "/")
		if host == "" {
			continue
		}
		if rest != "" {
			rest = sitePath(rest)
		}
		out[host] = append(out[host], rest)
	}
	return out
}

// sitePath is a URL's path as it is compared: decoded, and with no "." or
// ".." left in it. "" is the whole site's.
func sitePath(p string) string {
	if d, err := url.PathUnescape(p); err == nil {
		p = d
	}
	if p = path.Clean("/" + p); p == "/" {
		return ""
	}
	return p
}

// each calls f with the paths named of host and of every domain over it,
// until f says stop.
func (s siteSet) each(host string, f func(at string, paths []string) (stop bool)) bool {
	for at := host; ; {
		if paths, ok := s[at]; ok && f(at, paths) {
			return true
		}
		_, over, ok := strings.Cut(at, ".")
		if !ok {
			return false
		}
		at = over
	}
}

// allows is whether the page at p on host is on one of these sites. A
// domain is its subdomains too; one named with a path is that host alone,
// and its www.
func (s siteSet) allows(host, p string) bool {
	if s.each(host, func(at string, paths []string) bool {
		return slices.ContainsFunc(paths, func(under string) bool {
			return under == "" || (host == at || host == "www."+at) && underPath(p, under, true)
		})
	}) {
		return true
	}
	return slices.ContainsFunc(s["www."+host], func(under string) bool { return under == "" || underPath(p, under, true) })
}

// blocks is allows for sites shut out, which are read wide: a path is shut
// out on its subdomains too, and whatever its name goes on with.
func (s siteSet) blocks(host, p string) bool {
	return s.covers(host, p) ||
		slices.ContainsFunc(s["www."+host], func(under string) bool { return under == "" || underPath(p, under, false) })
}

// covers is whether every page under p on host is one of these sites'.
func (s siteSet) covers(host, p string) bool {
	return s.each(host, func(_ string, paths []string) bool {
		return slices.ContainsFunc(paths, func(under string) bool { return under == "" || underPath(p, under, false) })
	})
}

// underPath is whether p is under the path named, where "*" stands for
// anything: itself or what is below it when whole, else whatever begins
// with it, in either case of letters.
func underPath(p, under string, whole bool) bool {
	parts := strings.Split(under, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	expr := "(?is)^" + strings.Join(parts, ".*")
	if whole {
		expr = "(?s)^" + strings.Join(parts, "[^/]*") + "(/.*)?$"
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return !whole // too long to read: not allowed, and shut out
	}
	return re.MatchString(p)
}

// oneList says allowed and blocked as one list, for an API that takes only
// one of them: the allowed sites that aren't shut out. ok is false when
// that isn't the same: part of an allowed site is shut out, or none is left.
func oneList(allowed, blocked []string) (allow, block []string, ok bool) {
	if len(allowed) == 0 || len(blocked) == 0 {
		return allowed, blocked, true
	}
	named := func(string, []string) bool { return true }
	never := setOfSites(blocked)
	for _, s := range allowed {
		host, rest, _ := strings.Cut(s, "/")
		if rest != "" {
			rest = sitePath(rest)
		}
		if never.covers(host, rest) {
			continue
		}
		if never.each(host, named) {
			return nil, nil, false // a path of it is shut out
		}
		allow = append(allow, s)
	}
	only := setOfSites(allow)
	for _, s := range blocked {
		if host, _, _ := strings.Cut(s, "/"); only.each(host, named) {
			return nil, nil, false
		}
	}
	return allow, nil, len(allow) > 0
}

// groundingHost serves the addresses Google's search gives its pages by: a
// redirect to the page, whose title is the page's domain.
const groundingHost = "vertexaisearch.cloud.google.com"

// heldSites are the sites a search is held to, ready to look pages up in.
type heldSites struct {
	only, never siteSet
	held        bool // only is a list, whatever it holds
}

// sitesHeld are the sites the search of ctx is held to, nil when it is held
// to none. A search for images isn't: a picture's address is its host's.
func sitesHeld(ctx context.Context) *heldSites {
	sc := scopeOf(ctx)
	if sc == nil || sc.Images || len(sc.Only) == 0 && len(sc.Never) == 0 {
		return nil
	}
	return &heldSites{only: setOfSites(sc.Only), never: setOfSites(sc.Never), held: len(sc.Only) > 0}
}

// has is whether a page a search found, at link and titled title, is one
// the search may give. One whose address can't be read isn't.
func (h *heldSites) has(link, title string) bool {
	if h == nil {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := siteHost(u.Hostname())
	p := ""
	if u.Path != "" {
		// decoded already
		if p = path.Clean("/" + u.Path); p == "/" {
			p = ""
		}
	}
	if host == groundingHost {
		if host = siteHost(strings.TrimSpace(title)); !strings.Contains(host, ".") {
			return false
		}
		// its path isn't said: shut out if any of the site is
		if h.never.each(host, func(string, []string) bool { return true }) {
			return false
		}
		p = ""
	}
	if host == "" {
		return false
	}
	return (!h.held || h.only.allows(host, p)) && !h.never.blocks(host, p)
}

// pagesIn is the pages of pages the search of ctx may give.
func pagesIn(ctx context.Context, pages []foundPage) []foundPage {
	h := sitesHeld(ctx)
	if h == nil {
		return pages
	}
	return slices.DeleteFunc(pages, func(p foundPage) bool { return !h.has(p.URL, p.Title) })
}

// links are the addresses written in a text.
var links = lazyre.New(`(?i)https?://[^\s<>"'\x60\]\[(){}|\\^]+`)

// saidWithin is what a searcher's model said and the pages it found, held
// to the sites of ctx: as they are when every page it found or named is on
// them, else the pages that are, alone, as what it said came of the others
// too. Nothing is left when none is.
func saidWithin(ctx context.Context, said string, found []Hit) (string, []Hit) {
	h := sitesHeld(ctx)
	if h == nil {
		return said, found
	}
	in := make([]Hit, 0, len(found))
	for _, f := range found {
		if h.has(f.URL, f.Title) {
			in = append(in, f)
		}
	}
	if len(in) == 0 {
		return "", nil
	}
	if len(in) == len(found) && !slices.ContainsFunc(links.FindAllString(said, -1), func(l string) bool {
		l = strings.TrimRight(l, ".,;:!?*_")
		return !h.has(l, "") && !slices.ContainsFunc(in, func(f Hit) bool { return strings.TrimRight(f.URL, ".,;:!?*_") == l })
	}) {
		return said, found
	}
	pages := make([]foundPage, len(in))
	for i, f := range in {
		pages[i] = foundPage{Title: f.Title, URL: f.URL, Text: f.Cited, Age: f.PageAge}
	}
	text, _ := pagesSaid(pages)
	return text, in
}

// withSitesOf holds the searches of ctx to the sites req's web search is.
func withSitesOf(ctx context.Context, req *Request) context.Context {
	if !req.WebSearchScoped {
		return ctx
	}
	return withScope(ctx, scopeHeldTo(req.SearchAllowed, req.SearchBlocked))
}

// bothSites is the sites on both lists of allowed ones, where no list at
// all allows every site.
func bothSites(a, b []string) []string {
	if len(a) == 0 {
		return b
	}
	if len(b) == 0 {
		return a
	}
	in := func(sites []string, of siteSet) (out []string) {
		for _, s := range sites {
			host, rest, _ := strings.Cut(s, "/")
			if rest != "" {
				rest = sitePath(rest)
			}
			if host != "" && of.allows(host, rest) {
				out = append(out, s)
			}
		}
		return out
	}
	both := in(a, setOfSites(b))
	for _, s := range in(b, setOfSites(a)) {
		if !slices.Contains(both, s) {
			both = append(both, s)
		}
	}
	if len(both) == 0 {
		return []string{""} // no page is on both
	}
	return both
}

// firstPages is pagesIn's, as many as the search was asked for.
func firstPages(ctx context.Context, pages []foundPage) []foundPage {
	pages = pagesIn(ctx, pages)
	return pages[:min(len(pages), searchCount(ctx))]
}

// sitesIdentity tells a turn whose web search is held to some sites from
// one held to others, or to none (""), in a Claude Code run's key.
func (r *Request) sitesIdentity() string {
	if !r.WebSearchScoped {
		return ""
	}
	return "\x00sites\x00" + strings.Join(r.SearchAllowed, "\n") + "\x00" + strings.Join(r.SearchBlocked, "\n")
}

// sitesUnread is whether a body of its client's own API, which would be
// relayed to p as it came, names sites for its web search that aren't read
// there: Ark takes no filters (forArkSearch), a Chat plugin's search and
// Antigravity CLI's are told none, and xAI calls blocked_domains
// excluded_domains.
func sitesUnread(p provider.Provider, from provider.Protocol, model string, body []byte) bool {
	word := "omain" // domain and Domains, looked for before the body is parsed
	switch {
	case from == provider.Responses && p.Account == nil && provider.HostOf(p.Base(from)) == arkHost:
	case from == provider.Responses && siteShapeOf(p, from, model) == sitesXAI:
		word = "blocked_domains"
	case from == provider.Chat && chatPluginSearches(p):
	case from == provider.Anthropic && p.Account != nil && p.IsPlugin() && p.PluginProvider() == "agy-cli":
	default:
		return false
	}
	if !bodyHas(body, word) {
		return false
	}
	f := parsedOf(from, body, false, false)
	return f.ok && f.scoped
}

// searchesAnyTold is whether an API of p, asked for model, can be told the
// sites req's web search is held to.
func searchesAnyTold(p provider.Provider, model string, req *Request) bool {
	for _, proto := range []provider.Protocol{provider.Anthropic, provider.Responses, provider.Chat} {
		if (p.Account != nil || p.Base(proto) != "") && searchesFor(p, proto, model, req) {
			return true
		}
	}
	return false
}

// toldSites adds to the web_search tool magpie's searcher is asked with the
// sites the search of ctx is held to, when p can be told them: as one list,
// which is all Anthropic's takes. What the other would have said, or all of
// it where p is told none, is held to in what is found (saidWithin).
func toldSites(ctx context.Context, p provider.Provider, model string, tool map[string]any) {
	sc := scopeOf(ctx)
	if sitesHeld(ctx) == nil {
		return
	}
	allowed, blocked, ok := oneList(sc.Only, sc.Never)
	if !ok {
		allowed, blocked = sc.Only, nil
	}
	req := &Request{WebSearch: true, WebSearchScoped: true, SearchAllowed: allowed, SearchBlocked: blocked}
	if !searchesAnyTold(p, model, req) {
		return
	}
	if len(allowed) > 0 {
		tool["allowed_domains"] = allowed
	} else {
		tool["blocked_domains"] = blocked
	}
}

// scopeHeldTo is the scope of a search held to the sites given: every page it
// gives is one of theirs, and the first of them are asked for in the query
// (searchScoped).
func scopeHeldTo(allowed, blocked []string) *searchScope {
	return &searchScope{Allowed: sitesOf(allowed), Blocked: siteHosts(blocked), Only: allowed, Never: blocked}
}

// hostsIn is the host of each site.
func hostsIn(sites []string) []string {
	out := make([]string, len(sites))
	for i, s := range sites {
		out[i], _, _ = strings.Cut(s, "/")
	}
	return out
}

// siteHosts is sitesOf those shut out whole: a query can't shut out a path.
func siteHosts(sites []string) []string {
	return sitesOf(slices.DeleteFunc(slices.Clone(sites), hasPath))
}
