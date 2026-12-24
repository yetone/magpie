package agent

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// RenameProvider gives a provider another id (provider.Rename) and moves
// the agents on one of its models to the same model by the new id, each
// spelled the way the agent spells it, and what else in their configs names
// it (RenameRefs). It answers the agents it moved.
func RenameProvider(from, to string) ([]string, error) {
	from = strings.ToLower(strings.TrimSpace(from))
	to = strings.ToLower(strings.TrimSpace(to))
	moved, err := renameRefs(func(ref string) (string, bool) {
		if rest, ok := strings.CutPrefix(ref, from+"/"); ok && from != to {
			return to + "/" + rest, true
		}
		return "", false
	}, func() error { return provider.Rename(from, to) })
	if err != nil {
		return moved, err
	}
	if from != to {
		for _, a := range Detected() {
			if a.RenameRefs == nil || a.handWired() {
				continue
			}
			ok, err := a.RenameRefs(from, to)
			if err != nil {
				return moved, err
			}
			if ok && !slices.Contains(moved, a.Name) {
				moved = append(moved, a.Name)
			}
		}
	}
	SyncCatalog()
	return moved, nil
}

// RenameGroup gives a routing group another id (provider.RenameGroup) and
// moves the agents on it to group/<to>, as RenameProvider does a
// provider's: left on group/<from>, each agent named a group magpie no
// longer has, and the user had to pick the group again in every agent
// (lucis0116 on X). It answers the agents it moved.
func RenameGroup(from, to string) ([]string, error) {
	from = strings.ToLower(strings.TrimSpace(from))
	to = strings.ToLower(strings.TrimSpace(to))
	// a group the user listed by a name of their own (Group.ListedAs)
	// keeps it: the agents on its id go there, as the catalog lists it
	now := provider.ListedRef(to, provider.ListedAsOf(from))
	// a found group's agents may be on its auto/<model>, which the group
	// made the user's under to no longer answers to
	old := append([]string{provider.GroupPrefix + from}, provider.GroupRefs(from)...)
	moved, err := renameRefs(func(ref string) (string, bool) {
		if slices.Contains(old, ref) && from != to {
			return now, true
		}
		return "", false
	}, func() error { return provider.RenameGroup(from, to) })
	if err != nil {
		return moved, err
	}
	SyncCatalog()
	return moved, nil
}

// SaveGroup saves g (provider.SaveGroup) and, when that changes the id
// agents are given for it (its "Listed as", Group.ListedAs), moves the
// agents on the id it was listed by onto the new one, as RenameGroup
// does: the lists magpie writes into an agent name the group by its new
// id only, so an agent that checks its model against its list (OpenCode)
// would find it gone. The id it was listed by still reaches the group
// while no other takes it. It answers the agents it moved.
func SaveGroup(g provider.Group) ([]string, error) {
	return relisted(g.ID, g.ListedAs, func() error { return provider.SaveGroup(g) })
}

// SaveGroupPinnedSince is SaveGroup over provider.SaveGroupPinnedSince.
func SaveGroupPinnedSince(g provider.Group) ([]string, error) {
	return relisted(g.ID, g.ListedAs, func() error { return provider.SaveGroupPinnedSince(g) })
}

// RestoreGroup is provider.RestoreGroup, moving the agents on the group
// as SaveGroup does when the version is listed as another name than the
// group is now.
func RestoreGroup(id string, v int) ([]string, error) {
	restore := func() error { return provider.RestoreGroup(id, v) }
	vs, err := provider.GroupHistory(id)
	if err != nil {
		return nil, restore()
	}
	i := slices.IndexFunc(vs, func(x provider.GroupVersion) bool { return x.V == v })
	if i < 0 || vs[i].Kind == "found" {
		return nil, restore()
	}
	return relisted(id, vs[i].Group.ListedAs, restore)
}

// relisted runs save, which leaves the group id listed as listed, and
// moves every agent on the id it was listed as to the one it is now.
func relisted(id, listed string, save func() error) ([]string, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	was, now := provider.ListedRef(id, provider.ListedAsOf(id)), provider.ListedRef(id, listed)
	if id == "" || was == now {
		return nil, save()
	}
	old := []string{provider.GroupPrefix + id, was}
	moved, err := renameRefs(func(ref string) (string, bool) {
		if ref != now && slices.Contains(old, ref) {
			return now, true
		}
		return "", false
	}, save)
	if err != nil {
		return moved, err
	}
	SyncCatalog()
	return moved, nil
}

// renameRefs runs rename and then moves every field of a detected agent
// that was on a model whose ref renamed maps, to that model's new ref,
// spelled as the agent spells it. What the agents are on is read before
// rename: the pickers' options name the model by the ref it has then.
func renameRefs(renamed func(ref string) (string, bool), rename func() error) ([]string, error) {
	type move struct {
		a        *Agent
		key, val string
	}
	var moves []move
	var kept []*Agent
	for _, a := range Detected() {
		// a provider named magpie written by hand is the user's, the
		// models it names too (handWired)
		if a.handWired() {
			continue
		}
		if a.renameKept != nil {
			kept = append(kept, a)
		}
		vals := a.Values()
		for _, f := range a.Fields {
			v := vals[f.Key]
			if v == "" {
				continue
			}
			// the agent's suffix after the model (SplitSuffix) stays; a
			// list of models is the user's own, its names moved by
			// RenameRefs where the agent has one
			model, suffix, one := a.split(v)
			if !one {
				continue
			}
			nv := ""
			if f.Options != nil {
				for _, o := range f.Options(vals) {
					if o.Value != model {
						continue
					}
					if now, ok := renamed(o.Ref); ok {
						nv = strings.Replace(model, o.Ref, now, 1) + suffix
						break
					}
				}
			}
			if ref, ok := strings.CutPrefix(v, magpieID+"/"); nv == "" && ok {
				// the agent's value names magpie's model outright
				// (magpie/<ref>), with its suffix after it
				for _, r := range []string{ref, strings.TrimPrefix(model, magpieID+"/")} {
					if !strings.HasPrefix(ref, r) {
						continue
					}
					if now, ok := renamed(r); ok {
						nv = magpieID + "/" + now + strings.TrimPrefix(ref, r)
						break
					}
				}
			}
			if nv != "" && nv != v {
				moves = append(moves, move{a, f.Key, nv})
			}
		}
	}
	if err := rename(); err != nil {
		return nil, err
	}
	// what magpie remembers moves first: a field's Set reads it
	for _, a := range kept {
		a.renameKept(renamed)
	}
	var moved []string
	for _, m := range moves {
		if err := m.a.Apply(m.key, m.val); err != nil {
			return moved, err
		}
		if len(moved) == 0 || moved[len(moved)-1] != m.a.Name {
			moved = append(moved, m.a.Name)
		}
	}
	return moved, nil
}

// MoveOffAccountIDs moves each of the user's providers saved on a
// subscription's id (provider.OnAccountIDs) to a free one, the agents on it
// with it, so the subscription is listed once signed in: a "WorkBuddy" key
// saved as workbuddy before WorkBuddy's plan was a subscription hid it, and
// signing in to it said "signed in, but magpie can't list it". Run at
// start-up; errors are swallowed as RenameLegacy's are.
func MoveOffAccountIDs() {
	for _, id := range provider.OnAccountIDs() {
		_, _ = RenameProvider(id, provider.FreeID(id))
	}
}

// renameRef is one entry of an agent's enabledModels (StepCode's, Pi's
// and its forks') with magpie's provider from renamed to to. A glob or a thinking level after the model stays. An entry that
// does not name that provider is the user's and is left as it is.
func renameRef(s, from, to string) (string, bool) {
	rest, ok := strings.CutPrefix(s, magpieID+"/"+from+"/")
	if !ok {
		return s, false
	}
	return magpieID + "/" + to + "/" + rest, true
}

// renameRefList renames magpie/<from>/ entries. The model just set is
// appended before the old entry is renamed onto the same text, so that
// second copy is dropped. A list that names nothing of that provider is
// returned unchanged, a repeated entry of the user's included.
func renameRefList(pats []string, from, to string) ([]string, bool) {
	if len(pats) == 0 {
		return pats, false
	}
	out := make([]string, 0, len(pats))
	seen := map[string]bool{}
	fromRename := map[string]bool{}
	renamed := false
	for _, p := range pats {
		n, hit := renameRef(p, from, to)
		renamed = renamed || hit
		if seen[n] && (hit || fromRename[n]) {
			continue
		}
		if !seen[n] {
			seen[n] = true
			fromRename[n] = hit
		}
		out = append(out, n)
	}
	if !renamed {
		return pats, false
	}
	return out, true
}
