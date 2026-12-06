package provider

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

// A group magpie found (auto-…) that the user changed is theirs from the
// first save: it keeps its id in providers.json and no longer follows
// what magpie finds, but for the providers that serve its model since
// (joined). RefindGroup gives it back to magpie (chen on Discord: the
// only way back was to remove it and add it again): its record goes, so
// the group is the one magpie finds now, and the user's version stays in
// its history, a version they can go back to.

// refinding are the groups RefindGroup is giving back, each as magpie
// finds it: the version recorded for it is "found", that group, rather
// than "removed".
var refinding = struct {
	sync.Mutex
	to map[string]Group
}{to: map[string]Group{}}

// FoundChanged are the ids of the found groups the user changed that
// magpie still finds, each one RefindGroup can give back. None while
// found groups are off: magpie finds nothing to give them back to.
func FoundChanged() map[string]bool {
	out := map[string]bool{}
	f := storedFile()
	if f.NoAutoGroups {
		return out
	}
	var found []Group
	for _, g := range f.Groups {
		if g.Hidden || !strings.HasPrefix(g.ID, "auto-") {
			continue
		}
		if found == nil {
			found = foundGroups(providerEntries())
		}
		if slices.ContainsFunc(found, func(o Group) bool { return o.ID == g.ID }) {
			out[g.ID] = true
		}
	}
	return out
}

// RefindGroup turns a found group the user changed back into the one
// magpie finds now: their record of it goes from providers.json, and the
// group is magpie's again, following what it finds (a provider that
// serves the model since joins it, one that no longer does leaves it).
// Its history keeps the user's version, then this one as "found", so
// RestoreGroup goes back to theirs. Its id, and so the agents, the groups
// that have it in them and its place in the order, stay. Refused while
// magpie doesn't find it: the group would be gone, not given back.
func RefindGroup(id string) error {
	f, err := read()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(f.Groups, func(g Group) bool { return g.ID == id && !g.Hidden })
	if i < 0 {
		if slices.ContainsFunc(foundGroups(providerEntries()), func(g Group) bool { return g.ID == id }) {
			return nil // magpie's already
		}
		return fmt.Errorf("magpie has no group %q of yours", id)
	}
	name := f.Groups[i].Name
	if !strings.HasPrefix(id, "auto-") {
		return fmt.Errorf("%s wasn't found by magpie", name)
	}
	if f.NoAutoGroups {
		return fmt.Errorf("magpie finds no groups now: turn found groups on first, or %s would be gone", name)
	}
	found := foundGroups(providerEntries())
	j := slices.IndexFunc(found, func(g Group) bool { return g.ID == id })
	if j < 0 {
		return fmt.Errorf("magpie doesn't find %s now: no provider it groups serves its model, so it would be gone", name)
	}
	f.Groups = slices.Delete(f.Groups, i, i+1)
	refinding.Lock()
	refinding.to[id] = found[j]
	refinding.Unlock()
	defer func() {
		refinding.Lock()
		delete(refinding.to, id)
		refinding.Unlock()
	}()
	if err := store(f); err != nil {
		return err
	}
	// its shared link and where it was imported from were the user's
	// group's, as for one removed (groupshare)
	groupsGone([]string{id})
	return nil
}
