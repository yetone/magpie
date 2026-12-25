package provider

import (
	"cmp"
	"strings"
)

// A provider's models are listed for agents in one of three ways: every one
// of them; none, only through the routing groups they are in
// (Provider.Unlisted); or all but those in a group (Provider.HideGrouped,
// #2105). The last is judged list by list: a model leaves an agent's list
// only for a group that same list has, so none can go from a list with
// nothing there that reaches it. A request that names a model, and where a
// group sends its own, are the same whichever is chosen.

// leavesGrouped is whether p's models in a routing group are left to it.
func (p *Provider) leavesGrouped() bool { return p.HideGrouped && !p.Unlisted }

// listing says which of the catalog's models an agent's list has.
type listing struct {
	// kept are the models groups listing alone keep out, with those
	// groups' names (unlistedByGroups)
	kept map[string][]string
	// grouped are the models of the providers that leave theirs to groups,
	// with the groups that go to each (groupedModels)
	grouped map[string][]string
	// groups are the routing groups agent's list has, by id; read only
	// when grouped has a model
	groups map[string]Entry
	// ownToo is Codex's list, which keeps the models it reaches on its own
	// sign-in (catalogOf)
	ownToo bool
}

// listingFor is agent's listing of entries, "" no agent in particular.
func listingFor(agent string, entries []Entry) listing {
	l := listing{kept: unlistedByGroups(entries), grouped: groupedModels(entries), ownToo: strings.EqualFold(agent, "codex")}
	if len(l.grouped) == 0 {
		return l
	}
	// a group is in agent's list as catalogFor leaves it there: within what
	// the agent is narrowed to, picked for it, and with a member it may use
	names, narrowed := VisibleTo(agent)
	bars, off := KeptFrom(agent), ModelOff(agent)
	l.groups = map[string]Entry{}
	for _, g := range groupEntries(entries) {
		if narrowed && !Shows(names, g) || bars != nil && bars(g) || off(g.ID) {
			continue
		}
		l.groups[g.Group] = g
	}
	return l
}

// groupsOf are the groups in the list that the model id ("provider/model")
// is left to, none for one listed by itself.
func (l listing) groupsOf(id string) []Entry {
	var out []Entry
	for _, g := range l.grouped[id] {
		if e, ok := l.groups[g]; ok {
			out = append(out, e)
		}
	}
	return out
}

// leaves is whether e, a provider's model, is one agents are not listed.
func (l listing) leaves(e *Entry) bool {
	if e.Provider.Unlisted || len(l.kept[e.ID]) > 0 {
		return true
	}
	for _, g := range l.grouped[e.ID] {
		if _, ok := l.groups[g]; ok {
			return true
		}
	}
	return false
}

// has is whether the list has e, a provider's model.
func (l listing) has(e *Entry) bool { return !l.leaves(e) || l.ownToo && CodexOwn(*e) }

// groupedModels are the models of the providers that leave theirs to groups
// (leavesGrouped), by "provider/model", with the ids of the listed groups
// that go to each, in the lists' order; nil when no provider does. Read
// once for a catalog, whichever agents are listed from it, and shared, so
// only for reading.
//
// A group has the models a request to it can go to (membersFound): one a
// pattern matched, one a group in it brings, one at a level or on an
// account of its own; not one switched off in it, nor one of a group in it
// that is off. A manual group goes to the member picked and no other, so
// its other members stay listed: nothing in the list would reach them.
// The groups magpie found by itself count as the user's do. A model two
// providers have is listed as such a group's, over both, and that is the
// model scheduled over several providers this choice is for.
func groupedModels(entries []Entry) map[string][]string {
	return heldFrom("grouped models", entries, buildGroupedModels)
}

func buildGroupedModels(entries []Entry) map[string][]string {
	some := false
	for i := range entries {
		if entries[i].Provider.leavesGrouped() {
			some = true
			break
		}
	}
	if !some {
		return nil
	}
	all, find, off := sharedGroupsIn(entries), heldFrom("entries by", entries, entriesBy), disabledNow()
	out := map[string][]string{}
	for _, e := range groupEntries(entries) {
		g, ok := groupOf(all, e.Group)
		if !ok {
			continue
		}
		for _, m := range membersFound(entries, find, all, g, off, nil) {
			if !m.Provider.leavesGrouped() {
				continue
			}
			id := m.Provider.ID + "/" + m.Model
			if gs := out[id]; len(gs) == 0 || gs[len(gs)-1] != g.ID {
				out[id] = append(gs, g.ID)
			}
		}
	}
	return out
}

// LeftToGroups are the models agent's list leaves to its routing groups
// (Provider.HideGrouped), by "provider/model", with those groups' names;
// nil when there is none. The page says them.
func LeftToGroups(agent string) map[string][]string {
	entries := providerEntries()
	l := listingFor(agent, entries)
	if len(l.grouped) == 0 {
		return nil
	}
	out := map[string][]string{}
	for id := range l.grouped {
		for _, g := range l.groupsOf(id) {
			out[id] = append(out[id], cmp.Or(g.Name, g.Group))
		}
	}
	return out
}
