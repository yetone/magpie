package provider

import (
	"slices"
	"strings"
)

// An account turned off in its provider's list, or paused, is not one the
// user has left to spend (蛋仔 on Discord: a Plus account in use and three
// Free ones turned off, and the tray panel listed the Free ones and said
// "All 4 accounts · 30 days · free" over them). Its card is marked Off;
// the tray panel leaves it out, and the accounts' strip on the Usage page,
// the tray panel and a routing group's line leave it out of what is left
// together. The Usage page still lists it, as the provider's list does. A
// display mark alone: no reading or rule changes with it. It never takes a
// provider away: when every card of one would be marked, none is, as
// keepEachProvider does for windows.

// WithAccountsOff is qs with Off set on each card whose account its
// provider lists as neither in use nor next in line, or as paused: the
// rows the provider's editor greys. qs is left as it was.
func WithAccountsOff(qs []SubscriptionQuota) []SubscriptionQuota {
	if !slices.ContainsFunc(qs, func(q SubscriptionQuota) bool { return q.From == "" && q.User != "" }) {
		return qs
	}
	return accountsOff(qs, cardLogins())
}

// accountsOff marks qs's cards by ls, the accounts the cards are read
// for, matched as cardsToldPeers matches them (loginProvider and the name,
// in any case). An account listed twice under one name is off only when
// every one of it is. A card with no login here (a key's, another
// magpie's) is not known to be off, and stays unmarked.
func accountsOff(qs []SubscriptionQuota, ls []Login) []SubscriptionQuota {
	on := make(map[string]bool, len(ls))
	for _, l := range ls {
		k := loginProvider(l) + "/" + strings.ToLower(l.User)
		on[k] = on[k] || (l.Active || l.On) && !l.Paused
	}
	off := make([]bool, len(qs))
	kept := map[string]bool{} // a provider with a card that stays
	marked := false
	for i, q := range qs {
		if q.From == "" && q.User != "" {
			if in, found := on[q.Provider+"/"+strings.ToLower(q.User)]; found && !in {
				off[i], marked = true, true
				continue
			}
		}
		kept[q.Provider] = true
	}
	if !marked {
		return qs
	}
	var out []SubscriptionQuota
	for i, q := range qs {
		if !off[i] || !kept[q.Provider] {
			continue
		}
		if out == nil {
			out = slices.Clone(qs)
		}
		out[i].Off = true
	}
	if out == nil {
		return qs
	}
	return out
}
