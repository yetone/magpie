package provider

import (
	"slices"
	"strings"
)

// A Routing page's seat shows the windows of the account that count the
// model it was weighed for, and the account's own (chen on Discord: a
// WorkBuddy AI seat routed minimax-m4 listed the deepseek-v4.1-flash
// daily token window, which only that model draws on). The page can't
// tell a window's binding (Model, a plugin's list, a pool's members)
// from its name, so the card says it: Models are the models the card's
// account is listed with, and each model-scoped window's ForModels are
// those of them it counts, as routing reads it (CountsIn, by either id of
// a model the user gave an id of their own). A window with no ForModels
// counts every model, or none the card lists, which isn't known; a model
// not in Models isn't known either. Both are shown. A display mark alone:
// the Usage page, the provider's editor and routing read every window as
// they did.

// WithModelScope is qs with Models set on each card that has a
// model-scoped window bound to some of its account's models, and
// ForModels on each such window. Another magpie's cards are as it sent
// them; qs and its windows, which the caches share, are left as they were.
func WithModelScope(qs []SubscriptionQuota) []SubscriptionQuota {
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
		listed := cardListed(p, q)
		if len(listed) == 0 {
			continue
		}
		ids := p.ids()
		// each listed model by the id it is listed by and the vendor's own
		models, free := idList{}, idList{}
		isFree := p.FreeModels()
		for _, m := range listed {
			own := ids.ownOf(m)
			models.add(m, own)
			if isFree(m) || (own != "" && isFree(own)) {
				free.add(m, own)
			}
		}
		var ws []QuotaWindow
		for j, w := range q.Windows {
			if !modelScoped(w) {
				continue
			}
			counts := idList{}
			for _, m := range listed {
				if w.countsAs(q.Windows, m, ids) {
					counts.add(m, ids.ownOf(m))
				}
			}
			if len(counts.ids) == 0 {
				continue // bound to none the card lists: not known
			}
			if ws == nil {
				ws = slices.Clone(q.Windows)
			}
			ws[j].ForModels = counts.ids
		}
		if ws == nil {
			continue
		}
		if !copied {
			out, copied = slices.Clone(qs), true
		}
		out[i].Windows, out[i].Models, out[i].FreeModels = ws, models.ids, free.ids
	}
	return out
}

// cardListed are the models of q's account, p's: every one the provider
// lists or the user picked, and those picked for the account itself.
func cardListed(p Provider, q SubscriptionQuota) []string {
	all := idList{}
	for _, m := range KeptListing(p).Available {
		all.add(m.ID)
	}
	all.add(p.Models...)
	if ref, ok := cardAccount(p, q); ok {
		all.add(p.AccountModels[accountKey(ref)]...)
	}
	return all.ids
}

// idList is a list of model ids in the order added, each once by case.
type idList struct {
	ids  []string
	seen map[string]bool
}

func (l *idList) add(ids ...string) {
	for _, id := range ids {
		id = strings.TrimSpace(id)
		k := strings.ToLower(id)
		if id == "" || l.seen[k] {
			continue
		}
		if l.seen == nil {
			l.seen = map[string]bool{}
		}
		l.seen[k] = true
		l.ids = append(l.ids, id)
	}
}
