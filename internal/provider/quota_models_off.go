package provider

import (
	"slices"
	"strings"
)

// The windows Usage › Overview and the menu bar show of an account follow
// the models it serves (Axel Burks on Discord): a window that counts only
// models the account was set not to serve (its own list, AccountModels,
// or the provider's picks) says nothing about what the account can still
// be asked for. It is marked ModelsOff, and those two views leave it out;
// the provider's editor, routing, caps, alerts, history and what another
// magpie is told read the card whole. A display mark alone: no reading or
// rule changes with it. It never takes a provider away: when every card
// of one would be left with nothing, none of its windows is marked
// (keepEachProvider).

// WithModelsOff is qs with ModelsOff set on each window the card's account
// serves none of the models of (modelsOff). Another magpie's cards are as
// it sent them; qs and its windows, which the caches share, are left as
// they were.
func WithModelsOff(qs []SubscriptionQuota) []SubscriptionQuota {
	var ps []Provider
	out, copied := qs, false
	for i, q := range qs {
		if q.From != "" || q.Error != "" || !slices.ContainsFunc(q.Windows, modelScoped) {
			continue
		}
		if ps == nil {
			ps = sharedAll()
		}
		p, ok := find(ps, q.Provider)
		if !ok {
			continue
		}
		all, serves, ok := cardModels(p, q)
		if !ok {
			continue
		}
		ids := p.ids()
		var ws []QuotaWindow
		for j, w := range q.Windows {
			if modelsOff(q.Windows, w, all, serves, ids) {
				if ws == nil {
					ws = slices.Clone(q.Windows)
				}
				ws[j].ModelsOff = true
			}
		}
		if ws == nil {
			continue
		}
		if !copied {
			out, copied = slices.Clone(qs), true
		}
		out[i].Windows = ws
	}
	if copied {
		keepEachProvider(qs, out)
	}
	return out
}

// keepEachProvider takes the marks back off every card of a provider that
// would have none left to show (FakeshadowzZ on X: Devin's day and week
// count every model but its free ones, and with only free ones served its
// one card went from the tray panel, whose Arrange then called it hidden
// with a Show that could bring nothing back). The marks take an account's
// windows away, never a subscription: what is left of it is drawn whole. An
// account left with none beside others of its provider keeps its line there,
// saying so (besideShown in the Usage page's page.js). out is
// WithModelsOff's copy of qs, which stays as it was.
func keepEachProvider(qs, out []SubscriptionQuota) {
	shown := map[string]bool{}
	for _, q := range out {
		if q.Error != "" || q.Balance != "" || slices.ContainsFunc(q.Windows, func(w QuotaWindow) bool { return !w.ModelsOff }) {
			shown[q.Provider] = true
		}
	}
	for i, q := range out {
		if !shown[q.Provider] {
			out[i].Windows = qs[i].Windows
		}
	}
}

// ModelsShown is qs less the windows WithModelsOff marks, for a view that
// draws the cards itself (the menu bar's text and tooltip), and less a
// card left with neither a window nor a balance. qs is left as it was.
func ModelsShown(qs []SubscriptionQuota) []SubscriptionQuota {
	marked := WithModelsOff(qs)
	off := func(w QuotaWindow) bool { return w.ModelsOff }
	if !slices.ContainsFunc(marked, func(q SubscriptionQuota) bool { return slices.ContainsFunc(q.Windows, off) }) {
		return marked
	}
	// marked is a copy of qs when a window is marked, and each marked
	// card's windows a copy of their own
	out := marked[:0]
	for _, q := range marked {
		if slices.ContainsFunc(q.Windows, off) {
			if q.Windows = slices.DeleteFunc(q.Windows, off); len(q.Windows) == 0 && q.Balance == "" {
				continue
			}
		}
		out = append(out, q)
	}
	return out
}

// modelScoped is whether w counts some models only: one model's own
// window, a plugin's list (matches) or a pool's own window. Any other
// counts the whole account and is never left out.
func modelScoped(w QuotaWindow) bool {
	return w.Model != "" || w.matches != nil || w.PoolWindow()
}

// modelsOff is whether w, one of ws, counts some of the models all names
// and serves says the account serves none of them. A window that counts
// none of all (a link to models the provider doesn't list, a pool with no
// members known) isn't: what it counts isn't known, so it stays. The
// window's own binding (CountsIn, as routing reads it) decides, never its
// name, and by either id of a model the user lists by an id of their own
// (ids, SetModelID): a plugin's window names the vendor's id, a quota
// group's the one the model is listed by (countsAs). A pool's own window
// goes only with every member: one that stays, its models served or not
// known, keeps it (plugins#1891: Orchestrator, which agy-cli made a window
// of and the provider doesn't list, was left alone of its Gemini pool, and
// the menu bar showed it in the pool's place).
func modelsOff(ws []QuotaWindow, w QuotaWindow, all []string, serves func(string) bool, ids localIDs) bool {
	if !modelScoped(w) {
		return false
	}
	if w.PoolWindow() {
		for _, o := range PoolMembers(ws, w) {
			if !modelsOff(ws, o, all, serves, ids) {
				return false
			}
		}
	}
	bound := false
	for _, m := range all {
		if !w.countsAs(ws, m, ids) {
			continue
		}
		if serves(m) {
			return false
		}
		bound = true
	}
	return bound
}

// countsAs is CountsIn for model, one of a provider's models as it lists
// them, whose ids the user may have given (ids): a window counts it when
// it counts the model by the id it is listed by or by the vendor's own
// (OwnModelID). Axel Burks on Discord: a plugin's model listed as
// claude-opus-5.5, its week bound to the plugin's own id; read by the
// listed id alone, the week counted only the models still listed by the
// plugin's ids, all of them unchecked, and went from the Overview while
// claude-opus-5.5 was checked.
func (w QuotaWindow) countsAs(ws []QuotaWindow, model string, ids localIDs) bool {
	if w.CountsIn(ws, model) {
		return true
	}
	if own := ids.ownOf(model); own != model && w.CountsIn(ws, own) {
		return true
	}
	local, ok := ids.local[model]
	return ok && w.CountsIn(ws, local)
}

// cardModels are the models of q's account, p's: every one the provider
// lists or the user picked (all), and which of them it serves: picked for
// the provider, when the user picked (Models, Match), and for the
// account, when the user narrowed it (AccountServes). ok is false when it
// serves every model, when it is Usage only (ServesNone: kept for its
// balance and usage alone, so none of its windows is left out — TonyRL on
// Discord), or when the card's account can't be told.
func cardModels(p Provider, q SubscriptionQuota) (all []string, serves func(string) bool, ok bool) {
	if p.ServesNone() {
		return nil, nil, false
	}
	ref, ok := cardAccount(p, q)
	if !ok {
		return nil, nil, false
	}
	own := p.AccountModels[accountKey(ref)]
	picked := p.picking()
	if len(own) == 0 && !picked {
		return nil, nil, false
	}
	l := KeptListing(p)
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			all = append(all, id)
		}
	}
	for _, m := range l.Available {
		add(m.ID)
	}
	for _, id := range p.Models {
		add(id)
	}
	for _, id := range own {
		add(id)
	}
	var exposed map[string]bool
	// picks whose models the listing hasn't read yet name none: not
	// known, so they leave nothing out
	if picked && len(l.Exposed) > 0 {
		exposed = map[string]bool{}
		for _, m := range l.Exposed {
			exposed[m.ID] = true
		}
	}
	return all, func(m string) bool {
		return (exposed == nil || exposed[m]) && p.AccountServes(ref, m)
	}, true
}

// cardAccount is the account or key q is the card of, as AccountModels
// knows it: a signed-in account's name, a key's KeyID by the name its card
// is read under (cardKeys). ok is false when no one key has that name.
func cardAccount(p Provider, q SubscriptionQuota) (string, bool) {
	if p.Account != nil {
		if q.User != "" {
			return q.User, true
		}
		return p.Account.User, true
	}
	ref, n := "", 0
	for _, ck := range cardKeys(p) {
		if strings.EqualFold(ck.user, q.User) {
			ref, n = keyID(ck.key), n+1
		}
	}
	return ref, n == 1
}
