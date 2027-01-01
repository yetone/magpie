package gateway

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// A key held to a budget, models or accounts is told none of this
// magpie's quotas (#1981), unless the key's owner lets it be told those
// of what it may use (access.Key.Quotas, Kenoia, #2216). It is then told
// a card only when:
//
//   - the card's provider is one of this magpie's, in the catalog, and
//     the key may use one of its models, by the model's own id or
//     through a routing group the key may use: a provider with "Only
//     through routing groups" ticked is in the catalog through its
//     groups alone (huige545 on X: such a provider's quota was told to
//     no key), and a key held to one model was told no quota at all, as
//     a key held to some of a provider's models was told nothing of the
//     provider (Yi_timeL on X);
//   - the card's account or key serves one of those models: a key held
//     to every model the catalog lists of the provider by its own id is
//     told each of its accounts, one held to some only those that serve
//     one of them (AccountServes), on the accounts a routing group it
//     reaches them through is held to (Group.Accounts, Member.Account);
//     and
//   - the card's account or key is one the key may use (AllowsAccount):
//     when the key's account list names the provider, the card's account
//     must be one it names, matched by who is signed in or the key's
//     name; a card no account of the provider is known by is told to no
//     such key, nor to a key held to some of the provider's models alone
//     unless one of them is on every account.
//
// The quotas, their kept report, their history, the cards another magpie
// reads, a card's refresh and the accounts list all go through it. The
// accounts' lanes (/v1/magpie/concurrency) and the usage summary are
// still refused.

// quotaScope is what a held key with Quotas set may be told; nil is
// everything, for a key held to nothing and this machine's owner.
type quotaScope struct {
	who access.Identity
	// every is the providers the key may use every model of
	every map[string]bool
	// some is, for each provider the key may use some models of alone,
	// those models and the accounts each is on
	some map[string][]quotaGrant
	refs map[string][]provider.AccountRef
}

// quotaGrant is a model of a provider the key may use, and the accounts
// it reaches it on: on nil is every account, else on says one by its
// stable id or key fingerprint.
type quotaGrant struct {
	model string
	on    func(id string) bool
}

// scopeQuotas is the request's quota scope. It answers a held key that
// may not be told quotas 403 (refuseHeld) and says so with ok false.
func scopeQuotas(w http.ResponseWriter, r *http.Request) (*quotaScope, bool) {
	// the accounts the key may use, not those its agent was set to use
	// (#8635): the agent's choice says which serves it, not what it is told
	who := access.Caller(r.Context()).BeforeAgent()
	if !heldKey(who) {
		return nil, true
	}
	if !who.Quotas {
		refuseHeld(w, r, heldQuotasOff)
		return nil, false
	}
	return newQuotaScope(who, provider.Catalog()), true
}

func newQuotaScope(who access.Identity, catalog []provider.Entry) *quotaScope {
	s := &quotaScope{who: who, every: map[string]bool{}, some: map[string][]quotaGrant{}, refs: map[string][]provider.AccountRef{}}
	allowed := map[string][]quotaGrant{}
	for _, e := range catalog {
		if e.Group != "" || e.Provider == nil || e.Provider.ID == "" {
			continue
		}
		id := e.Provider.ID
		if !modelAllowed(who, *e.Provider, e.Model) {
			s.every[id] = false
			continue
		}
		if _, seen := s.every[id]; !seen {
			s.every[id] = true
		}
		allowed[id] = append(allowed[id], quotaGrant{model: e.Model})
	}
	// a routing group the key may use is each of its members, on the
	// accounts the group, and each group in it it is reached through,
	// hold it to
	var find func(string) (provider.Group, []provider.Member, bool)
	for _, e := range catalog {
		if e.Group == "" {
			continue
		}
		if find == nil {
			find = provider.GroupFinder()
		}
		g, ms, ok := find(e.ID)
		if !ok || !groupAllowed(who, g, ms) {
			continue
		}
		for _, m := range keyMembers(who, ms) {
			if m.Provider.ID == "" || s.every[m.Provider.ID] {
				continue
			}
			// a member a spent limit of the key's counts is not its, as
			// a model's own id is not (modelAllowed)
			if _, spent := spentFor(who, m.Provider, m.Model); spent {
				continue
			}
			allowed[m.Provider.ID] = append(allowed[m.Provider.ID], quotaGrant{model: m.Model, on: memberAccounts(g, m)})
		}
	}
	for id, gs := range allowed {
		if !s.every[id] {
			s.some[id] = gs
		}
	}
	return s
}

// memberAccounts is the accounts of its provider a routing group g's
// member m is sent on: the one it names, else those g and every group
// it is reached through allow; nil for every one.
func memberAccounts(g provider.Group, m provider.Member) func(string) bool {
	var holds [][]string
	for _, h := range append([]provider.Group{g}, m.Via...) {
		if len(h.Accounts) > 0 {
			holds = append(holds, h.Accounts)
		}
	}
	if m.Account == "" && len(holds) == 0 {
		return nil
	}
	pid := m.Provider.ID
	return func(id string) bool {
		if m.Account != "" && !strings.EqualFold(m.Account, pid+"/"+id) {
			return false
		}
		for _, h := range holds {
			if !(access.Identity{Accounts: h}).AllowsAccount(pid, id) {
				return false
			}
		}
		return true
	}
}

// provider says the key may be told provider id's quota at all.
func (s *quotaScope) provider(id string) bool {
	if s == nil {
		return true
	}
	return s.every[id] || len(s.some[id]) > 0
}

// providers are the providers the key may be told a quota of, sorted.
func (s *quotaScope) providers() []string {
	ps := []string{}
	for id := range s.every {
		if s.provider(id) {
			ps = append(ps, id)
		}
	}
	for id := range s.some {
		if _, seen := s.every[id]; !seen {
			ps = append(ps, id)
		}
	}
	slices.Sort(ps)
	return ps
}

// account says the key may be told provider id's account or key a: one
// it may use, serving a model of the provider the key may use.
func (s *quotaScope) account(id string, a provider.AccountRef) bool {
	if s == nil {
		return true
	}
	if !s.provider(id) || !s.who.AllowsAccount(id, a.ID) {
		return false
	}
	if s.every[id] {
		return true
	}
	p, err := provider.Find(id)
	if err != nil {
		return false
	}
	ref := a.User
	if a.Key {
		ref = a.ID
	}
	for _, g := range s.some[id] {
		if (g.on == nil || g.on(a.ID)) && p.AccountServes(ref, g.model) {
			return true
		}
	}
	return false
}

// card says the key may be told the card of provider id's account user.
func (s *quotaScope) card(id, user string) bool {
	if s == nil {
		return true
	}
	if !s.provider(id) {
		return false
	}
	if len(s.who.Accounts) == 0 && s.every[id] {
		return true
	}
	refs, ok := s.refs[id]
	if !ok {
		p, err := provider.Find(id)
		if err != nil {
			return false
		}
		refs = p.AccountIDs()
		s.refs[id] = refs
	}
	// a provider's only key has a card named by no one (cardKeys)
	if strings.TrimSpace(user) == "" && len(refs) == 1 {
		return s.account(id, refs[0])
	}
	matched := false
	for _, a := range refs {
		if !strings.EqualFold(strings.TrimSpace(a.User), strings.TrimSpace(user)) {
			continue
		}
		// two accounts or keys shown by one name: the key may be told
		// both, or is told neither's card
		if !s.account(id, a) {
			return false
		}
		matched = true
	}
	if matched {
		return true
	}
	// a card no account is known by: only for a provider the key's list
	// names no account of, which it uses on every one, and of which it may
	// use every model or one on every account
	if !s.who.AllowsAccount(id, "") {
		return false
	}
	return s.every[id] || slices.ContainsFunc(s.some[id], func(g quotaGrant) bool { return g.on == nil })
}

// cards is cs as the key may be told them.
func (s *quotaScope) cards(cs []provider.SubscriptionQuota) []provider.SubscriptionQuota {
	if s == nil {
		return cs
	}
	out := []provider.SubscriptionQuota{}
	for _, q := range cs {
		if q.From == "" && s.card(q.Provider, q.User) {
			out = append(out, q)
		}
	}
	return out
}

// writeCards answers another magpie the cards the key may be told. A key
// told none of the cards here is answered as held: the other magpie then
// shows the key's own limit, not that nothing was read here, which a
// refresh wouldn't change.
func writeCards(w http.ResponseWriter, r *http.Request, s *quotaScope) {
	// without the accounts left off here, which routing here never picks
	// (#8353)
	all := provider.PeerCards(time.Now())
	cs := s.cards(all)
	if len(cs) == 0 && len(all) > 0 {
		refuseHeld(w, r, heldRefused)
		return
	}
	// each window's whole (Holds), reckoned here from the calls routed
	// here, which the other magpie can't (linkaww on Discord: a Docker
	// magpie's Codex card had none on the computer reading it). A held key
	// is told none, as in quotas.
	if s == nil && provider.ReckonHolds != nil {
		cs = provider.ReckonHolds(cs, time.Now())
	}
	// with what routing reads of each window, so the other magpie can
	// weigh this one by them (#6708)
	writeJSON(w, 200, map[string]any{"object": "list", "data": provider.ToldRouting(cs)})
}

// quotas is qs as the key may be told them. A window's whole (Holds,
// #2333, and Spend) is left out: it is reckoned from every call routed
// through the account, other keys' and the owner's too, which a held key
// is not told.
func (s *quotaScope) quotas(qs []provider.Quota) []provider.Quota {
	if s == nil {
		return qs
	}
	out := []provider.Quota{}
	for _, q := range qs {
		if q.From == "" && s.card(q.Provider, q.User) {
			ws := make([]provider.QuotaSpan, len(q.Windows))
			for i, w := range q.Windows {
				w.Holds, w.HoldsWhy, w.Spend, w.SpendWhy = nil, "", nil, ""
				ws[i] = w
			}
			q.Windows = ws
			out = append(out, q)
		}
	}
	return out
}

// histories is hs as the key may be told them.
func (s *quotaScope) histories(hs []provider.QuotaHistory) []provider.QuotaHistory {
	if s == nil {
		return hs
	}
	out := []provider.QuotaHistory{}
	for _, h := range hs {
		if s.card(h.Provider, h.User) {
			out = append(out, h)
		}
	}
	return out
}
