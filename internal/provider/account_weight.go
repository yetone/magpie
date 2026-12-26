package provider

// An account's weight (rubbzha on X): a subscription routed by weight
// spreads its requests over its accounts as a provider's keys are (#841),
// each by the weight set beside it — a Max account allowing several times
// what a Pro one does takes that many requests for each the Pro one takes,
// so both are used to the end rather than the first run out mid-task. It
// is kept per account by its name in lower case (AccountWeights), as its
// other settings are; one with none weighs 1. Nothing sets one for the
// user, whatever the plan: the plans' allowances aren't told in requests.

import (
	"cmp"
	"fmt"
)

// AccountWeight is the weight of the account user of p under Weighted
// routing, 1 when it has none. The accounts All and AlsoOn give carry it,
// as the gateway routes them; it is read from p alone, with no file read,
// as it is asked for every account of every request weighed.
func (p *Provider) AccountWeight(user string) float64 {
	if len(p.AccountWeights)+len(p.AccountWeightTenths) == 0 {
		return 1
	}
	k := accountKey(user)
	return joinWeight(p.AccountWeights[k], p.AccountWeightTenths[k])
}

// AccountWeightsShown is each account's weight that isn't 1, by its name
// in lower case; nil for none.
func (p *Provider) AccountWeightsShown() map[string]float64 {
	return joinWeights(p.AccountWeights, p.AccountWeightTenths)
}

// SetAccountWeight gives the account ref of the subscription id its weight
// under Weighted routing, MinWeight to MaxKeyWeight; 0 or 1 is the
// default, kept as none.
func SetAccountWeight(id, ref string, weight float64) error {
	if weight != 0 && !weightOK(weight) {
		return fmt.Errorf("an account's weight is %v to %d, not %v", MinWeight, MaxKeyWeight, weight)
	}
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.Account == nil {
		return fmt.Errorf("%s has keys, not subscription accounts: a key's weight is set on the key", p.Name)
	}
	r, ok := p.accountRef(ref)
	if !ok {
		return fmt.Errorf("%s has no account %q", p.Name, ref)
	}
	k := accountKey(r)
	weight = cmp.Or(weight, 1)
	if WeightTenths(p.AccountWeight(r)) == WeightTenths(weight) {
		return nil
	}
	m := p.AccountWeightsShown()
	if m == nil {
		m = map[string]float64{}
	}
	m[k] = weight // 1, the default, is left out
	p.AccountWeights, p.AccountWeightTenths = splitWeights(m)
	return Save(*p)
}

// normalAccountWeights is the weights kept as whole and tenths as they are
// kept: keys in lower case, weights within MinWeight–MaxKeyWeight, the
// default 1 left out; nil for none.
func normalAccountWeights(whole, tenths map[string]int) (map[string]int, map[string]int) {
	if len(whole)+len(tenths) == 0 {
		return nil, nil
	}
	out := map[string]float64{}
	for u, w := range joinWeights(whole, tenths) {
		if u = accountKey(u); u != "" {
			out[u] = min(w, MaxKeyWeight)
		}
	}
	return splitWeights(out)
}
