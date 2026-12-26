package provider

import (
	"errors"
	"strings"
)

// A subscription's name is its vendor's ("Claude Code", "WorkBuddy AI"),
// long beside a model in an agent's narrow list (VIDDsys39 on X). The user
// may give it a short one, Provider.DisplayName, for the lists: magpie's
// own, its usage cards, and the model names an agent's picker shows. Those
// ask for it (Provider.Shown). Name stays the vendor's, so nothing else
// changes with it: a request, an error or a tool's answer that names the
// provider reaches a model, and says what it said before. The id is what
// routing, usage records and agents' configs go by, so nothing is moved. A
// provider of keys has no need of one: its Name is the user's.

// Shown is the provider's name for a list: the user's own for it, else
// Name. It is never written into what a model reads.
func (p *Provider) Shown() string {
	if p.ShownAs != "" {
		return p.ShownAs
	}
	return p.Name
}

// ErrDisplayNameTaken is a display name another provider goes by.
var ErrDisplayNameTaken = errors.New("That name is taken")

// showDisplayNames gives the subscriptions in accounts, a part of all, the
// names the user gave them. One another provider goes by, taken since it
// was given (a provider added or renamed to it), isn't shown: two never
// look the same.
func showDisplayNames(all, accounts []Provider) {
	var taken map[string]bool
	for i := range accounts {
		p := &accounts[i]
		if p.DisplayName == "" {
			continue
		}
		if taken == nil {
			taken = make(map[string]bool, len(all))
			for _, q := range all {
				taken[strings.ToLower(q.Name)] = true
			}
		}
		k := strings.ToLower(p.DisplayName)
		if taken[k] && k != strings.ToLower(p.Name) {
			continue
		}
		taken[k] = true
		p.ShownAs = p.DisplayName
	}
}

// displayNameFor is name as the subscription id may keep it: "" when it is
// its vendor's own, and refused when another provider goes by it. The one
// it has already is kept whatever has come since, so that a save of
// something else isn't refused for it.
func displayNameFor(id, name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || name == ownStored().picks[id].DisplayName {
		return name, nil
	}
	for _, p := range All() {
		if p.ID == id {
			if name == p.Name {
				return "", nil
			}
			continue
		}
		if strings.EqualFold(name, p.Name) || strings.EqualFold(name, p.Shown()) {
			return "", ErrDisplayNameTaken
		}
	}
	return name, nil
}

// displayNames are the names the user gave subscriptions, by id, for what
// is named apart from the list (a usage card); nil, and no list made, when
// there are none.
func displayNames() map[string]string {
	given := false
	for _, p := range ownStored().picks {
		given = given || p.DisplayName != ""
	}
	if !given {
		return nil
	}
	out := map[string]string{}
	for _, p := range All() {
		if p.ShownAs != "" {
			out[p.ID] = p.ShownAs
		}
	}
	return out
}
