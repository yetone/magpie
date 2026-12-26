package provider

// What a Fetch models changed in a provider's list: the models it lists
// now that the list before didn't, and those it listed before and no
// longer does. A count alone ("OpenRouter: 312 models") left the user to
// remember the last one (chen on Discord). It is the vendor's list as the
// editor lists it (Available, the models the count counts: a model's
// thinking levels as one, a model by the id the user gave it), not the
// picks; a first fetch, with no list before it, says nothing.

import (
	"slices"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// ListChange is how a fetched list differs from the one before it.
type ListChange struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// ListedIDs are the ids of the models p lists from its vendor's list, and
// whether it has had one: false before its first fetch, when what it
// lists is magpie's catalog, not the vendor's answer.
func (p *Provider) ListedIDs() (map[string]bool, bool) {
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
func (p *Provider) ListChangeSince(before map[string]bool, had bool) *ListChange {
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

// RecentFor is how lately a model has to have come into a vendor's list
// for RecentIDs to name it.
const RecentFor = 7 * 24 * time.Hour

// RecentIDs are the ids, among ms (p's Available), of the models its
// fetched list first had within RecentFor before now, those of its first
// fetch aside (catalog.LiveRecent): what the editor marks new where it
// has kept no record of the models the user has seen. A plugin's list,
// which is the plugin's and not a fetched one, has none.
func (p *Provider) RecentIDs(ms []catalog.Model, now time.Time) []string {
	if _, _, ok := p.live(); !ok {
		return nil
	}
	r := catalog.LiveRecent(p.ID, RecentFor, now)
	if len(r) == 0 {
		return nil
	}
	var out []string
	for _, m := range ms {
		if r[m.ID] {
			out = append(out, m.ID)
		}
	}
	return out
}
