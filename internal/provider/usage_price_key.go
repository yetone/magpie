package provider

import (
	"crypto/sha256"
	"fmt"
)

// usagePriceKept is what UsagePriceKey keeps.
type usagePriceKept struct {
	key string
	ids []string
}

// UsagePriceKey is what of the providers usage's prices and names hang
// on: each provider's id, where it is, its catalogs, whether it is a
// plugin, an account or keyed, an account's plan (a plan prices calls
// too: Codex's auto-review is free on a paid ChatGPT plan only,
// ChatGPTReviewFree), and the names usage counts models under
// (UsageNamesKey). ids are the providers', in order, for keys of a
// caller's own; shared, so only read.
//
// It is kept across requests while the Stamp stays the same (keptOf), as
// the catalog is. Built afresh, it built every provider and the found
// groups at each Usage poll, as a Hold lasts a second and the polls come
// a few seconds apart: ~23 MB of the 105 MB a Usage page open in
// `magpie web` allocated in two minutes. An account another program
// signs in to is seen within keptFor, as the catalog sees it.
func UsagePriceKey() (key string, ids []string) {
	defer Hold()()
	k := keptOf("usage-price", func() usagePriceKept {
		h := sha256.New()
		fmt.Fprint(h, UsageNamesKey())
		all := sharedAll()
		ids := make([]string, len(all))
		for i, p := range all {
			ids[i] = p.ID
			fmt.Fprintf(h, "%q:%q:%v:%t:%t:%t;", p.ID, p.Where(), p.Catalogs(), p.IsPlugin(), p.Account == nil, p.Key != "")
			if p.Account != nil {
				fmt.Fprintf(h, "%q;", p.Account.Plan)
			}
		}
		return usagePriceKept{fmt.Sprintf("%x", h.Sum(nil)), ids}
	})
	return k.key, k.ids
}
