package provider

// What a Fetch models changed in a provider's list: the models it lists
// now that the list before didn't, and those it listed before and no
// longer does. A count alone ("OpenRouter: 312 models") left the user to
// remember the last one (chen on Discord). It is the vendor's list as the
// editor lists it (Available, the models the count counts: a model's
// thinking levels as one, a model by the id the user gave it), not the
// picks; a first fetch, with no list before it, says nothing.

import "slices"

// ListChange is how a fetched list differs from the one before it.
type ListChange struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// ListedIDs are the ids of the models p lists from its vendor's list, and
// whether it has had one: false before its first fetch, when what it
// lists is magpie's catalog, not the vendor's answer.
func (p Provider) ListedIDs() (map[string]bool, bool) {
	if _, ok := p.Listed(); !ok {
		return nil, false
	}
	ms := p.Available()
	out := make(map[string]bool, len(ms))
	for _, m := range ms {
		out[m.ID] = true
	}
	return out, true
}

// ListChangeSince is how the list p has now differs from before, the
// ListedIDs read before the fetch; nil when either has no list.
func (p Provider) ListChangeSince(before map[string]bool, had bool) *ListChange {
	if !had {
		return nil
	}
	now, ok := p.ListedIDs()
	if !ok {
		return nil
	}
	c := ListChange{Added: []string{}, Removed: []string{}}
	for id := range now {
		if !before[id] {
			c.Added = append(c.Added, id)
		}
	}
	for id := range before {
		if !now[id] {
			c.Removed = append(c.Removed, id)
		}
	}
	slices.Sort(c.Added)
	slices.Sort(c.Removed)
	return &c
}
