package provider

// A routing group's "Listed as" (Group.ListedAs, 煮酒 on Discord): the
// id agents are given for it, as a model's own "Listed as" is
// (localid.go). A group's id is lowercase (GroupSlug), so a user who
// wants their agents to show GLM-5.3-Flash lists the group glm-5.3-flash
// so: the catalog names it group/GLM-5.3-Flash (Group.Ref), and every
// list and config built from the catalog with it.
//
// Inside magpie the group keeps its id: members, rules, classifiers, a
// key's limits and the usage log name it group/<id>, and a request for
// group/<listed>, in any case, is taken back to that before anything
// reads it (CanonicalRef), as a found group's auto/<model> is. group/<id>
// stays the group's too. A listed name never shadows another group: it
// is no other group's id, former id or listed name (cleanListedAs), a
// group's own id wins over a listed name written into the file by hand,
// and a bare id is a provider's model before it is a listed name
// (listedIn).

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// listedLongest is how long a listed name may be.
const listedLongest = 100

// cleanListedAs is g's listed name as kept beside the groups of f: trimmed,
// "" when it is the group's own id. It is refused when it isn't an id an
// agent's config can hold (letters, digits, dots and dashes), when the
// group is one magpie found (listed by its auto/<model>), or when it
// would name another group: that group's id, a former id or its listed
// name, in any case.
func cleanListedAs(g Group, groups []Group) (string, error) {
	l := strings.TrimSpace(g.ListedAs)
	if l == "" || l == g.ID {
		return "", nil
	}
	if strings.HasPrefix(g.ID, "auto-") {
		return "", fmt.Errorf("%s is a group magpie found, listed by its model's id (auto/<model>): it takes no name of its own to be listed as", g.Name)
	}
	if !listedName(l) {
		return "", fmt.Errorf("a group is listed as letters, digits, dots and dashes, starting with a letter or digit, at most %d, not %q", listedLongest, l)
	}
	if strings.HasPrefix(strings.ToLower(l), "auto-") {
		return "", fmt.Errorf("%q starts like the groups magpie finds (auto-…): pick another name to list %s as", l, g.Name)
	}
	for _, o := range groups {
		if o.ID == g.ID {
			continue
		}
		if strings.EqualFold(o.ID, l) || strings.EqualFold(o.ListedAs, l) || slices.ContainsFunc(o.Former, func(id string) bool { return strings.EqualFold(id, l) }) {
			return "", fmt.Errorf("group/%s names the group %s already: pick another name to list %s as", l, cmp.Or(o.Name, o.ID), g.Name)
		}
	}
	return l, nil
}

// listedTaken is the error for an id a group would take (a new group's,
// a rename's) that another group is listed as.
func listedTaken(id string, groups []Group) error {
	for _, o := range groups {
		if o.ID != id && o.ListedAs != "" && strings.EqualFold(o.ListedAs, id) {
			return fmt.Errorf("the group %s is listed as group/%s: pick another id", cmp.Or(o.Name, o.ID), o.ListedAs)
		}
	}
	return nil
}

// listedName is whether l can be a listed name: ASCII letters, digits,
// dots and dashes, a letter or digit first.
func listedName(l string) bool {
	if l == "" || len(l) > listedLongest {
		return false
	}
	for i := 0; i < len(l); i++ {
		c := l[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case (c == '.' || c == '-') && i > 0:
		default:
			return false
		}
	}
	return true
}

// listedIndex is the listed names of the groups providers.json has.
type listedIndex struct {
	// byName: a listed name, lowercase, to its group's id
	byName map[string]string
	// ofID: a group's id to its listed name
	ofID map[string]string
	// ids: every group's id and former id, which a listed name never
	// takes from it
	ids map[string]bool
}

var listedMemo struct {
	sync.Mutex
	at *Group
	n  int
	v  listedIndex
}

// listedGroups is the listed names of the groups saved, built again only
// when providers.json is (storedFile's parse is kept until it changes):
// CanonicalRef asks it for every group/<id> it is given.
func listedGroups() listedIndex {
	gs := storedFile().Groups
	var at *Group
	if len(gs) > 0 {
		at = &gs[0]
	}
	listedMemo.Lock()
	defer listedMemo.Unlock()
	if at != nil && listedMemo.at == at && listedMemo.n == len(gs) {
		return listedMemo.v
	}
	var v listedIndex
	for _, g := range gs {
		if g.ListedAs == "" || g.Hidden {
			continue
		}
		if v.byName == nil {
			v.byName, v.ofID, v.ids = map[string]string{}, map[string]string{}, map[string]bool{}
		}
		v.byName[strings.ToLower(g.ListedAs)] = g.ID
		v.ofID[g.ID] = g.ListedAs
	}
	if v.byName != nil {
		for _, g := range gs {
			v.ids[g.ID] = true
			for _, id := range g.Former {
				v.ids[id] = true
			}
		}
	}
	listedMemo.at, listedMemo.n, listedMemo.v = at, len(gs), v
	return v
}

// splitGroupRef is ref, group/<name>[:effort][1m], in its parts: the
// name, ":<effort>" when one of MemberEfforts follows it, and whether
// Claude Code's [1m] mark does.
func splitGroupRef(ref string) (name, level string, marked, ok bool) {
	s := strings.TrimSpace(ref)
	s, marked = strings.CutSuffix(s, "[1m]")
	name, ok = strings.CutPrefix(s, GroupPrefix)
	if !ok || name == "" {
		return "", "", false, false
	}
	if i := strings.LastIndex(name, ":"); i > 0 && slices.Contains(MemberEfforts, strings.ToLower(name[i+1:])) {
		name, level = name[:i], ":"+strings.ToLower(name[i+1:])
	}
	return name, level, marked, true
}

func joinGroupRef(name, level string, marked bool) string {
	out := GroupPrefix + name + level
	if marked {
		out += "[1m]"
	}
	return out
}

// listedCanonical is CanonicalRef of a group/<name>: the group listed as
// name, in any case, by its own id, the effort and [1m] after it kept;
// ref as it is when name is a group's own or former id, or no group's
// listed name.
func listedCanonical(ref string) string {
	idx := listedGroups()
	if len(idx.byName) == 0 {
		return ref
	}
	name, level, marked, ok := splitGroupRef(ref)
	if !ok || idx.ids[name] {
		return ref
	}
	gid, ok := idx.byName[strings.ToLower(name)]
	if !ok {
		return ref
	}
	return joinGroupRef(gid, level, marked)
}

// listedPublic is PublicRef of a group/<id>: group/<listed> for a group
// listed so, the effort and [1m] after it kept; ref as it is for any
// other.
func listedPublic(ref string) string {
	idx := listedGroups()
	if len(idx.ofID) == 0 {
		return ref
	}
	name, level, marked, ok := splitGroupRef(listedCanonical(ref))
	if !ok {
		return ref
	}
	l, ok := idx.ofID[name]
	if !ok {
		return ref
	}
	return joinGroupRef(l, level, marked)
}

// ListedAsOf is the name the group id is listed as (Group.ListedAs), ""
// for none or no such group.
func ListedAsOf(id string) string {
	return listedGroups().ofID[strings.ToLower(strings.TrimSpace(id))]
}

// ListedRef is the id agents are given for the group id once it is listed
// as listed: group/<listed>, or group/<id> when listed is empty or the id
// itself, as cleanListedAs keeps it.
func ListedRef(id, listed string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if l := strings.TrimSpace(listed); l != "" && l != id {
		return GroupPrefix + l
	}
	return GroupPrefix + id
}

// listedIn is the group of all listed as the bare id, by its own id
// (GroupFor): never one a provider serves a model by that id, which is
// that provider's.
func listedIn(all []Group, id string) (string, bool) {
	i := slices.IndexFunc(all, func(g Group) bool {
		return !g.Hidden && g.ListedAs != "" && strings.EqualFold(g.ListedAs, id)
	})
	if i < 0 {
		return "", false
	}
	for _, e := range providerEntries() {
		if e.Model == id || e.ID == id {
			return "", false
		}
	}
	return GroupPrefix + all[i].ID, true
}
