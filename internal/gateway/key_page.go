package gateway

import (
	"cmp"
	_ "embed"
	"net/http"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// KeyPagePath is the page a gateway key's holder opens in a browser at the
// address they reach the gateway at (zytszone on X: magpie shared with a
// whole department, whose people can't be given the admin's app). It asks
// for their key and shows, from keyInfo, that key's own name, limits,
// usage and models, and the setup to paste into Claude Code, Codex or an
// OpenAI-compatible client, with the address it was opened at as the base
// URL.
const KeyPagePath = "/me"

// keyPageData is the key page's own route.
const keyPageData = "/v1/magpie/me"

//go:embed keypage.html
var keyPageHTML []byte

// keyPageOpen: r asks for the key page itself, which lanGuard serves to
// another machine without a key while magpie is shared: it is the same
// bytes for everyone and has no data in it. Its data (keyInfo) needs the
// key as every other route does.
func keyPageOpen(r *http.Request) bool {
	return r.URL.Path == KeyPagePath && r.URL.RawPath == "" && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// keyPage serves the key page. It loads nothing from anywhere else, posts
// nothing and can't be framed, so a page that tricks a holder into
// opening it can't read or steer what they type into it.
func (s *Server) keyPage(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-cache")
	w.Write(keyPageHTML)
}

// keyPageUsage are the periods the key page sums its key's calls over.
var keyPageUsage = []usage.Period{usage.Today, usage.Week, usage.Month}

// keyInfo is what the calling gateway key may know of itself, for the key
// page: its name, its limits and what it has spent of them, its calls
// over today, 7 and 30 days and the models it called most, and the models
// it may use. Nothing in it is another key's, an account's, a provider's
// key or the admin's: no account names, no other key, no secret (the
// holder typed theirs). No key, a wrong one, one turned off and magpie's
// own token (which is no gateway key) are answered 401 alike.
func (s *Server) keyInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Has("key") {
		writeError(w, provider.Chat, http.StatusBadRequest, "send the gateway key as Authorization: Bearer <key> or x-api-key, never in the address")
		return
	}
	who := access.Caller(r.Context())
	if who.KeyID == "" || who.KeyID == usage.NoCallerKey {
		writeError(w, provider.Chat, http.StatusUnauthorized, "send an enabled gateway key as Authorization: Bearer <key> or x-api-key")
		return
	}
	limits := budget.All(access.Key{ID: who.KeyID, Name: who.KeyName, Limit: who.Limit, More: who.More}, limitClock())
	if who.Issuer != nil && len(who.Issuer.Limits()) > 0 {
		for _, st := range budget.All(access.Key{ID: who.Issuer.KeyID, Name: who.Issuer.KeyName, Limit: who.Issuer.Limit, More: who.Issuer.More}, limitClock()) {
			st.Issuer = true
			limits = append(limits, st)
		}
	}
	if limits == nil {
		limits = []budget.Status{}
	}
	limits = forHolder(limits)
	sums := map[string]keyPageTotals{}
	// the models it called most, as their vendors name them
	top := []keyPageModel{}
	for _, p := range keyPageUsage {
		page, err := usage.QueryPageContext(r.Context(), p, usage.Filter{CallerKey: who.KeyID}, 0, 1)
		if usageBusy(w, err) {
			return
		}
		sums[string(p)] = keyPageSum(page.Sum)
		if p != usage.Month {
			continue
		}
		for _, sh := range page.By["model"] {
			if len(top) < 8 {
				top = append(top, keyPageModel{ID: sh.ID, keyPageTotals: keyPageSum(sh.Totals)})
			}
		}
	}
	models := []keyPageChoice{}
	tiers := map[string]string{}
	// a read-only key is refused every model (readOnlyGuard)
	if !who.ReadOnly {
		// as /v1/models tells this key, for no agent in particular
		shown, _ := provider.CatalogFor("")
		shown = keyListed(r, "", shown, provider.ModelOff(""))
		labels := provider.Labels(shown)
		models = keyPageChoices(r, shown)
		for i := range models {
			models[i].Label = labels[i]
		}
		for tier, i := range keyPageTiers(shown) {
			tiers[tier] = cmp.Or(models[i].Claude, models[i].ID)
		}
	}
	writeJSON(w, 200, map[string]any{
		// the usage log couldn't be read to its end: the usage says less than
		// was used, or nothing (which file it is, is the admin's to know)
		"unread":    usage.LogUnread() != nil,
		"name":      who.KeyName,
		"readOnly":  who.ReadOnly,
		"limits":    limits,
		"usage":     sums,
		"topModels": top,
		"models":    models,
		"tiers":     tiers,
		"version":   Version,
	})
}

// keyPageTiers are the models the key page's Claude Code setup names for
// Claude Code's opus, sonnet and haiku tiers (ANTHROPIC_DEFAULT_<TIER>_MODEL):
// of the models the key may use, the newest Claude model of each family,
// the first listed of a version served by more than one. A tier with none
// is left out, as is a routing group, which isn't one model of a family.
// The model picked on the page is ANTHROPIC_MODEL alone: written into every
// tier, a pick of Opus ran Claude Code's small asks (a session's title,
// Explore subagents, WebFetch's reading), meant for Haiku, on Opus, and
// /model's sonnet and haiku on it too (strinah on Discord).
// Each is its index in shown.
func keyPageTiers(shown []provider.Entry) map[string]int {
	out := map[string]int{}
	best := map[string][2]int{}
	for i, e := range shown {
		if e.Group != "" {
			continue
		}
		m := e.Model
		if m == "" {
			m = e.ID
		}
		t := claudeTier(m)
		if t == "" || t == "fable" {
			continue
		}
		major, minor, ok := claudeVersionOf(m)
		if !ok {
			continue
		}
		if b, seen := best[t]; seen && (major < b[0] || major == b[0] && minor <= b[1]) {
			continue
		}
		best[t] = [2]int{major, minor}
		out[t] = i
	}
	return out
}

// keyPageChoice is a model the key page lists: its id, and the plain name
// its setups write in place of the id, where one does (keyPageChoices).
type keyPageChoice struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Plain  string `json:"plain,omitempty"`  // in another client's and the test
	Claude string `json:"claude,omitempty"` // in Claude Code's
	Codex  string `json:"codex,omitempty"`  // in Codex's
}

// keyPageChoices are the models of shown as the key page gives them. A
// setup that named "company/claude-sonnet-5" was answered 404 on every
// computer it had been copied to once the admin put another provider in
// company's place, so a setup names the model by its plain name,
// claude-sonnet-5, wherever this key's request for it is served that
// model, whichever provider serves it then.
//
// The model's first row alone, and only while the plain name goes to that
// row's provider, as the page shows it: the other rows are the same model
// from another provider, and picking one of them is choosing that provider,
// as its prefix says. A routing group's row has no provider in its id, and
// stays as it is. The id stays too where the plain name isn't served to the
// key, or is another model (plainServed), and in the setup of an agent whose
// plain names the gateway takes elsewhere: Claude Code's while this
// computer's own has a model set for the name's tier (claudeTierStandIn),
// and either's while its own subscription here, another provider than the
// row's, serves the model (ownFirst).
func keyPageChoices(r *http.Request, shown []provider.Entry) []keyPageChoice {
	defer provider.Hold()()
	find := provider.GroupFinder()
	out := make([]keyPageChoice, len(shown))
	seen := map[string]bool{}
	for i, e := range shown {
		out[i].ID = e.ID
		if e.Group != "" || e.Model == "" || seen[e.Model] {
			continue
		}
		seen[e.Model] = true
		if !plainServed(r, find, e) {
			continue
		}
		out[i].Plain = e.Model
		if claudeTierStandIn(r, "claude", e.Model) == "" && !ownElsewhere(r, "claude", e) {
			out[i].Claude = e.Model
		}
		if !ownElsewhere(r, "codex", e) {
			out[i].Codex = e.Model
		}
	}
	return out
}

// ownElsewhere says agent's request of r's key for e's model by its plain
// name goes to the agent's own subscription here, and that isn't e.
func ownElsewhere(r *http.Request, agent string, e provider.Entry) bool {
	to, ok := ownFirst(r, agent, e.Model)
	return ok && to != e.ID
}

// plainServed says a request of r's key for e's model by its plain name is
// served that model by e's provider now, routed as serve routes it
// (keyGroupFor, then Resolve). It isn't when the name is a routing group's
// of the user's own, which may hold any model; when the group found for the
// model asks another provider first (groupAsks); when the key may not use
// where it goes; when the name is an id with a slash whose first part is a
// provider of the user's, which it then names; when the model is disabled
// by that name; or when found groups are off and several providers serve
// it, as some agents are refused it there (provider.OffSpread).
func plainServed(r *http.Request, find func(string) (provider.Group, []provider.Member, bool), e provider.Entry) bool {
	if provider.BareSpread(e.Model) {
		return false
	}
	if _, off := idOff(e.Model); off {
		return false
	}
	if _, off := untickedOff(e.Model); off {
		return false
	}
	who, held := keyHolds(r)
	if gid, ok := keyGroupFor(r, e.Model); ok {
		g, ms, ok := find(gid)
		if !ok || len(ms) == 0 || !foundGroup(g) || !groupGiven(r, who, held, g, ms) {
			return false
		}
		ms = openMembers(r, ms)
		same := provider.AutoGroupOf(e.Provider.ID, e.Model)
		for _, m := range ms { // the user may have put another model in it
			if provider.AutoGroupOf(m.Provider.ID, m.Model) != same {
				return false
			}
		}
		return groupAsks(r, g, ms) == e.Provider.ID
	}
	p, model, ok := provider.Resolve(e.Model)
	return ok && p.ID == e.Provider.ID && model == e.Model // e is listed: the key's own
}

// groupAsks is the provider a request of r's key to g would go to first
// now, "" with none: planned as serve plans it, by the key's routing, the
// group's pauses, without the models it keeps for its rules, and the models
// and accounts the key is held to, but dry, as a preview is (PlanGroup), so
// no pool's turn is taken.
func groupAsks(r *http.Request, g provider.Group, ms []provider.Member) string {
	who, held := keyHolds(r)
	g = keyRouted(who, g.Live())
	ms, _ = provider.PausedOut(g, ms, "", "", ruleClock(), amountUsed)
	ms, _ = provider.RuleOnlyOut(g, ms, provider.NoRules)
	if len(ms) == 0 {
		return ""
	}
	cs, pl := planGroupAs(g, ms, planFrom, true)
	if _, accounts := accountHolds(r); held || accounts {
		cs, _, _ = allowedCandidates(who, cs, pl, groupKeeps(who, g, ms))
	}
	if len(cs) == 0 {
		return ""
	}
	return cs[0].p.ID
}

// keyPageTotals are the sums the key page shows of a key's calls.
type keyPageTotals struct {
	Calls      int     `json:"calls"`
	Errors     int     `json:"errors"`
	Input      int     `json:"input"`
	Output     int     `json:"output"`
	CacheRead  int     `json:"cache_read"`
	CacheWrite int     `json:"cache_write"`
	Cost       float64 `json:"cost"`
	Unpriced   int     `json:"unpriced"`
}

type keyPageModel struct {
	ID string `json:"id"`
	keyPageTotals
}

func keyPageSum(t usage.Totals) keyPageTotals {
	return keyPageTotals{Calls: t.Calls, Errors: t.Errors, Input: t.Input, Output: t.Output, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite, Cost: t.Cost, Unpriced: t.Unpriced}
}
