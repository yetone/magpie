package provider

import (
	"slices"
	"strings"
)

// A group in a group the user made that names a group magpie found
// ("group/auto-…") stays linked to the model that group stood for when it
// was put there (cheez_ai on X). A found group is keyed by how magpie
// reads its model's name, and that reading changes under it: a release
// told apart (2c96e9862f split deepseek-v4.1-flash's group into its 1214
// and 1017 releases' groups), a maker's name merged, a provider gone so
// that one provider is left. Looked up by its id alone, the group in the
// group kept only what was left under that id, or nothing at all, and
// none of it was said anywhere. So such a group in a group is every
// found group that is it or was (Group.Former), and a found group of one
// provider when it has dropped to one: their models in that order, as
// one group in the group, routed as the user's group routes it (Within).
// The groups magpie found stay its own: nothing is stored for them.
//
// A group of the user's, a found one they changed included, is its own
// and is never merged with others: a group in a group naming it is it, or,
// once renamed, the group renamed from it (as a request to its old id
// goes there: routedGroupOf). A found group the user removed is nothing.

// linkedSub is the group "group/<gid>" stands for as a group in a group
// (see above): a group of the user's as it is, the groups magpie found
// for it as one, in the first one's name. entries are those all was
// found among. ok is false when none is.
func linkedSub(entries []Entry, all []Group, gid string) (Group, bool) {
	if g, ok := groupOf(all, gid); ok && !g.Auto {
		return g, true
	}
	if _, ok := groupOf(all, gid); !ok {
		// renamed: the user's group that had this id
		for _, g := range all {
			if !g.Auto && !g.Hidden && slices.Contains(g.Former, gid) {
				return g, true
			}
		}
	}
	linked := linkedFound(entries, all, gid)
	switch len(linked) {
	case 0:
		return Group{}, false
	case 1:
		return linked[0], true
	}
	// several: one group of their models, in the first one's name, as
	// a found group has no routing, rules or weights of its own to lose
	out := cloneGroup(linked[0])
	for _, g := range linked[1:] {
		for _, m := range g.routes() {
			if !slices.Contains(out.Members, m) {
				out.Members = append(out.Members, m)
			}
		}
	}
	return out, true
}

// linkedFound are the groups magpie finds now for what the found group
// gid stood for: itself, those whose models were in it (Former), and,
// where fewer than two providers serve one, its group of one: the first
// of these listed first. None when the user removed gid, or turned found
// groups off.
func linkedFound(entries []Entry, all []Group, gid string) []Group {
	if !strings.HasPrefix(gid, "auto-") || hiddenGroup(all, gid) {
		return nil
	}
	var out []Group
	take := func(g Group) {
		if !g.Hidden && !slices.ContainsFunc(out, func(o Group) bool { return o.ID == g.ID }) {
			out = append(out, g)
		}
	}
	if g, ok := groupOf(all, gid); ok && g.Auto {
		take(g)
	}
	for _, g := range all {
		if g.Auto && slices.Contains(g.Former, gid) {
			take(g)
		}
	}
	// those one provider alone serves now: no found group of their own
	// unless the user asked for groups of one, and none the user removed
	// or changed (all has those under the same id)
	for _, g := range foundOfOne(entries) {
		if (g.ID == gid || slices.Contains(g.Former, gid)) && !slices.ContainsFunc(all, func(o Group) bool { return o.ID == g.ID }) {
			take(g)
		}
	}
	return out
}

// hiddenGroup reports whether the user removed the found group id: all
// has it hidden, or providers.json does while magpie finds it no more.
func hiddenGroup(all []Group, id string) bool {
	if slices.ContainsFunc(all, func(g Group) bool { return g.ID == id && g.Hidden }) {
		return true
	}
	return slices.ContainsFunc(heldOf("file", load).Groups, func(g Group) bool { return g.ID == id && g.Hidden })
}

// foundOfOne are the groups magpie would find were a model one provider
// serves a group too (AutoGroupsOfOne), those it stores none of: none
// when found groups are off, or groups of one are on (the groups have
// them then). Held while a request holds the catalog.
func foundOfOne(entries []Entry) []Group {
	f := heldOf("file", load)
	if f.NoAutoGroups || f.AutoGroupsOfOne {
		return nil
	}
	return heldFrom("found-of-one", entries, func(es []Entry) []Group {
		var out []Group
		for _, g := range foundGroupsOf(es, 1) {
			if len(g.Members) == 1 && !slices.ContainsFunc(f.Groups, func(o Group) bool { return o.ID == g.ID }) {
				out = append(out, g)
			}
		}
		return out
	})
}

// linksTo reports whether the member ref, as a group in a group, reaches
// the group id: it names id, or names a found group id is one of now
// (linkedFound).
func linksTo(entries []Entry, all []Group, ref, id string) bool {
	gid, ok := strings.CutPrefix(ref, GroupPrefix)
	if !ok {
		return false
	}
	if gid == id {
		return true
	}
	if g, ok := groupOf(all, gid); ok && !g.Auto {
		return false
	}
	return slices.ContainsFunc(linkedFound(entries, all, gid), func(g Group) bool { return g.ID == id })
}

// LinkedGroup is the group the member "group/<id>" of a group of the
// user's stands for (linkedSub), and how many of its models are ready
// now: more than the group of that id has when magpie found the model
// under other ids since, and some when that id is gone. ok is false when
// it stands for none.
func LinkedGroup(id string) (Group, int, bool) {
	entries := providerEntries()
	all := sharedGroupsIn(entries) // read only: what it gives is copied
	g, ok := linkedSub(entries, all, strings.TrimPrefix(id, GroupPrefix))
	if !ok {
		return Group{}, 0, false
	}
	return cloneGroup(g), len(membersIn(entries, all, g)), true
}
