package provider

import (
	"fmt"
	"maps"
	"slices"

	"github.com/yetone/magpie/internal/catalog"
)

// A model the user added to some of a provider's accounts or keys
// (AccountAdded), beyond its list: DD on Discord has several Claude
// setup-token accounts, one given Claude Mythos 5.2, and no list says so
// (a setup-token account's Claude Code keeps no catalog of what it was
// given). The id is listed with the provider's models (withAdded), so an
// agent can pick it, and routing sends it to the accounts that added it
// alone (AccountServes, AccountsFor): the others would only answer 404.
// One the provider lists anyway (the vendor's list or models.dev has it)
// still goes to every account its list serves, the adders first.

// withAdded is ms with every model id an account or key added that ms
// lacks, after them, each once.
func (p *Provider) withAdded(ms []catalog.Model) []catalog.Model {
	if len(p.AccountAdded) == 0 {
		return ms
	}
	var add []catalog.Model
	for _, id := range p.addedIDs() {
		if slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == id }) ||
			slices.ContainsFunc(add, func(m catalog.Model) bool { return m.ID == id }) {
			continue
		}
		add = append(add, catalog.Model{ID: id, Name: id, Provider: p.firstCatalog(), Efforts: p.knownElsewhere(id)})
	}
	if len(add) == 0 {
		return ms
	}
	if !p.IsAzure() {
		add = catalog.NamedOwned(add, ms...)
	}
	return append(slices.Clip(ms), add...)
}

// addedIDs is every id the accounts and keys added, in their keys' order,
// each once.
func (p *Provider) addedIDs() []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(p.AccountAdded)) {
		for _, id := range p.AccountAdded[k] {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// accountAdds says the account or key ref added model, by the id asked
// or the vendor's own.
func (p *Provider) accountAdds(ref, model string) bool {
	ms := p.AccountAdded[accountKey(ref)]
	if len(ms) == 0 {
		return false
	}
	return slices.Contains(ms, model) || slices.Contains(ms, p.OwnModelID(model))
}

// addedOnly says model is one an account or key added that the provider
// doesn't list otherwise: it goes to those that added it alone. Read only
// for a model added somewhere, so the provider's list is built for no
// other request.
func (p *Provider) addedOnly(model string) bool {
	own := p.OwnModelID(model)
	added := false
	for _, ms := range p.AccountAdded {
		if slices.Contains(ms, model) || slices.Contains(ms, own) {
			added = true
			break
		}
	}
	if !added {
		return false
	}
	return !slices.ContainsFunc(p.ids().list(p.availableUnadded()), func(m catalog.Model) bool {
		return m.ID == model || m.ID == own
	})
}

// AccountAddedOf is the model ids the account or key ref of the provider
// id added beyond the provider's list.
func AccountAddedOf(id, ref string) ([]string, error) {
	p, err := Find(id)
	if err != nil {
		return nil, err
	}
	r, ok := p.accountRef(ref)
	if !ok {
		return nil, fmt.Errorf("%s has no account or key %q", p.Name, ref)
	}
	return p.AccountAdded[accountKey(r)], nil
}

// SetAccountAdded gives the account or key ref of the provider id the
// model ids it serves beyond the provider's list; none takes them off.
func SetAccountAdded(id, ref string, models []string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	r, ok := p.accountRef(ref)
	if !ok {
		if p.Account == nil {
			return fmt.Errorf("%s has no key %q", p.Name, ref)
		}
		return fmt.Errorf("%s has no account %q", p.Name, ref)
	}
	ms := normalModels(models)
	key := accountKey(r)
	if slices.Equal(ms, p.AccountAdded[key]) {
		return nil
	}
	am := maps.Clone(p.AccountAdded)
	if len(ms) == 0 {
		delete(am, key)
	} else {
		if am == nil {
			am = map[string][]string{}
		}
		am[key] = ms
	}
	p.AccountAdded = am
	// an account whose own list (AccountModels) leaves the provider's
	// models out serves what it added as well: AccountServes asks
	// accountAdds first
	return Save(*p)
}
