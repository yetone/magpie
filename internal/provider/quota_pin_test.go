package provider

import "testing"

// #9883: a card names its account by the pin GET /v1/magpie/accounts
// lists, only when exactly one account or key of this computer's is it.
func TestCardAccountIn(t *testing.T) {
	sub := Provider{ID: "codex", Account: &Account{Agent: "codex"}}
	one := []AccountRef{{ID: "id-a", User: "a@example.com"}}
	two := []AccountRef{{ID: "id-a", User: "a@example.com"}, {ID: "id-b", User: "b@example.com"}}
	same := []AccountRef{{ID: "id-a", User: "a@example.com"}, {ID: "id-a2", User: "A@example.com "}}
	keys := Provider{ID: "relay", Key: "k-one", Keys: []KeyAccount{{Name: "Same", Key: "k-two"}}}
	lone := Provider{ID: "relay", Key: "k-one", Keys: []KeyAccount{{Name: "Off", Key: "k-off", Off: true}}}
	keyRefs := func(p Provider) []AccountRef { return p.AccountIDs() }
	for _, c := range []struct {
		name string
		p    Provider
		refs []AccountRef
		q    SubscriptionQuota
		want string
	}{
		{"an account by its email, in other case", sub, two, SubscriptionQuota{User: " B@Example.com"}, "id-b"},
		{"a card naming no account, of the only one", sub, one, SubscriptionQuota{}, "id-a"},
		{"a card naming no account, of one of two", sub, two, SubscriptionQuota{}, ""},
		{"an email no account goes by", sub, two, SubscriptionQuota{User: "c@example.com"}, ""},
		{"an email two accounts go by", sub, same, SubscriptionQuota{User: "a@example.com"}, ""},
		{"a key by its fingerprint", keys, keyRefs(keys), SubscriptionQuota{User: "Same", Key: keyID("k-two")}, keyID("k-two")},
		{"a key no longer the provider's", keys, keyRefs(keys), SubscriptionQuota{User: "Same", Key: keyID("k-gone")}, ""},
		{"a key by its name alone, two of it", keys, keyRefs(keys), SubscriptionQuota{User: "Same"}, ""},
		{"the one card of two keys in use", keys, keyRefs(keys), SubscriptionQuota{}, ""},
		{"the one card of the only key in use", lone, keyRefs(lone), SubscriptionQuota{}, keyID("k-one")},
	} {
		if got := cardAccountIn(c.p, c.refs, c.q); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A remote magpie's card, a gateway key's and one of a provider not here
// have no pin: they are no account of this computer's.
func TestCardPinNotThisComputers(t *testing.T) {
	var c cardPins
	for _, q := range []SubscriptionQuota{
		{Provider: "office/codex", User: "a@example.com", From: "office"},
		{Provider: "office/~keys", GatewayKey: &GatewayKeyLimit{}},
		{Provider: "no-such-provider-9883"},
		{},
	} {
		if got := c.pin(q); got != "" {
			t.Errorf("%+v: pin %q", q, got)
		}
	}
}
