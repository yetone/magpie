package provider

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// A ChatGPT or Copilot account is offered only the picks its list has
// (exposedOf): the backend refused every request for gpt-5.5 once ChatGPT
// stopped listing it, and the old pick still led Cindy's list (#4772). But
// a list isn't everything the backend answers for: gpt-5.6-sol was hidden
// in ChatGPT's list and sleepy_bin_cat's sessions on it went on, while the
// id typed in Codex's editor was refused a setting ("codex has no model
// gpt-5.6-sol") and offered nowhere. They reached it by adding magpie to
// itself as a provider. An id typed while the list lacks it is the user's
// own choice, and is kept apart from a pick made from the list
// (Provider.ByHand): it is offered, and what the vendor says to a request
// for it is the vendor's to say.

// listBinds says the provider's account is offered only the picks its list
// has, so an id typed by hand has to be told from them.
func (p *Provider) listBinds() bool {
	return p.Account != nil && (p.Account.listedOnly || p.Account.unusable != nil)
}

// typedByHand says the user typed model in while the list lacked it.
func (p *Provider) typedByHand(model string) bool { return slices.Contains(p.ByHand, model) }

// keptPick says a pick the account's list doesn't offer is offered all the
// same: one the user typed in, or one ChatGPT's list still has but hides.
// ChatGPT hides a model it is retiring, with an upgrade to the next on it,
// and still answers it: gpt-5.6-sol on 12-23, which sleepy_bin_cat had
// typed before ByHand was kept. gpt-5.5 was gone from the list altogether
// when the backend refused it (#4772), and such a pick stays out.
func (p *Provider) keptPick(model string) bool {
	return p.typedByHand(model) || p.Account.listedOnly && slices.Contains(catalog.LiveHidden(p.ID), p.OwnModelID(model))
}

// byHandWith is what p.ByHand is saved as: those kept before, and those
// this save says were typed that the list doesn't have now, of the ids
// still picked. The save says which were typed, since the picks alone
// can't: an editor opened before ChatGPT dropped a model still sends that
// old pick. An id the list has now is a pick like any other, and goes when
// the list drops it.
func byHandWith(p Provider, was *Provider) []string {
	var kept, typed []string
	for _, id := range p.Models {
		if was != nil && was.typedByHand(id) {
			kept = append(kept, id)
		} else if p.typedByHand(id) {
			typed = append(typed, id)
		}
	}
	if len(typed) == 0 {
		return kept
	}
	q, err := Find(p.ID)
	if err != nil || !q.listBinds() {
		return kept // its picks are offered whatever its list has
	}
	avail := q.Available()
	for _, id := range typed {
		if !slices.ContainsFunc(avail, func(m catalog.Model) bool { return m.ID == id }) {
			kept = append(kept, id)
		}
	}
	return kept
}

// RefusedAlike says the vendor's answer to p's account, that it doesn't
// serve model, goes for q's as well, another account of the subscription:
// both are ChatGPT accounts on one plan, and neither's own list has the
// model. ChatGPT gives models by plan, so a pool of Plus accounts is asked
// an unlisted model once, not each account in turn. It doesn't go for one
// whose list has it or was never fetched, one on another plan or on a plan
// magpie doesn't know, or one the user added the model to (AccountAdded).
// Nor for Copilot's accounts, which may each be let use a model or not by
// the organization that pays for them.
func (p *Provider) RefusedAlike(q *Provider, model string) bool {
	a, b := p.Account, q.Account
	if a == nil || b == nil || !a.listedOnly || !b.listedOnly || p.ID != q.ID || a.Plan == "" || !strings.EqualFold(a.Plan, b.Plan) {
		return false
	}
	own := p.OwnModelID(model)
	return !a.Lists(own) && !b.Lists(own) && !q.accountAdds(b.User, model)
}

// ListedAlike says model, which p's account's own list lacks, is likely
// p's all the same: q, another ChatGPT account on p's plan, has it on its
// list. ChatGPT gives models by plan, and an account's list can go without
// one its plan has (Kautism on Discord: of two Plus accounts, the one with
// its allowance left had GPT-6.3 Astra off its list). Not for an account on
// another plan or on one magpie doesn't know.
func (p *Provider) ListedAlike(q *Provider, model string) bool {
	a, b := p.Account, q.Account
	if a == nil || b == nil || !a.listedOnly || !b.listedOnly || p.ID != q.ID || a.Plan == "" || !strings.EqualFold(a.Plan, b.Plan) {
		return false
	}
	own := p.OwnModelID(model)
	return !a.Lists(own) && b.Lists(own)
}
