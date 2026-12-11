package provider

import "strings"

// A quota card's Pin is the account or key it is of, as GET
// /v1/magpie/accounts lists it (pin, "<provider>/<id>") and
// X-Magpie-Account takes it (#9883, Infinitary): a client showing what is
// left of a model's allowance finds the accounts that serve the model in
// that list (?models=1), and the card of each by its pin. A card's name
// alone (User) didn't do: two keys may share a name, and a provider's one
// key's card names none.
//
// A card gets a Pin only when exactly one account or key of this
// computer's is known to be it:
//
//   - a key's card by the fingerprint it carries (SubscriptionQuota.Key),
//     on a provider with several keys; one with no fingerprint and no name
//     is the provider's one card, read with its first key, and is that
//     key's while it is the only key in use (cardKeys);
//   - a signed-in account's card by its email or login (User), when one
//     account alone goes by it, or the provider's only account when the
//     card names none.
//
// Anything else gets none: a remote magpie's card (From), a card two
// accounts go by, one no account is known by. A client then has no
// allowance to show for it, rather than another account's.

// cardPins finds cards' pins, the providers and their accounts read once
// for a report.
type cardPins struct {
	ps   map[string]*Provider
	refs map[string][]AccountRef
}

// pin is q's Pin, "" when it isn't known.
func (c *cardPins) pin(q SubscriptionQuota) string {
	if q.From != "" || q.Provider == "" || q.GatewayKey != nil {
		return ""
	}
	if c.ps == nil {
		c.ps, c.refs = map[string]*Provider{}, map[string][]AccountRef{}
		all := sharedAll()
		for i := range all {
			c.ps[all[i].ID] = &all[i]
		}
	}
	p := c.ps[q.Provider]
	if p == nil {
		return ""
	}
	refs, ok := c.refs[p.ID]
	if !ok {
		refs = p.AccountIDs()
		c.refs[p.ID] = refs
	}
	if id := cardAccountIn(*p, refs, q); id != "" {
		return p.ID + "/" + id
	}
	return ""
}

// cardAccountIn is the id among refs, p's accounts or keys (AccountIDs),
// of the one q is the card of; "" when not exactly one is known to be.
func cardAccountIn(p Provider, refs []AccountRef, q SubscriptionQuota) string {
	if p.Account == nil {
		var want string
		switch {
		case q.Key != "":
			want = q.Key
		case strings.TrimSpace(q.User) == "" && len(cardKeys(p)) == 1:
			want = keyID(p.Key)
		default:
			return ""
		}
		for _, r := range refs {
			if r.Key && r.ID == want {
				return r.ID
			}
		}
		return ""
	}
	user := accountKey(q.User)
	if user == "" {
		if len(refs) == 1 {
			return refs[0].ID
		}
		return ""
	}
	found := ""
	for _, r := range refs {
		if r.Key || accountKey(r.User) != user {
			continue
		}
		if found != "" {
			return ""
		}
		found = r.ID
	}
	return found
}
