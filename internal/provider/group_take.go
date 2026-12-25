package provider

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// ErrNotTaken is a newer version of a shared group that TakeShared can't
// make the group here into as it is: the user is asked instead.
var ErrNotTaken = errors.New("this version needs a look before it is taken")

// TakeShared makes group gid the version s of what it is shared as
// (PublicGroup) with nobody asked: only what is there and nothing in its
// stead. s names the user's own providers "custom"; each is the one the
// group here goes by (ownRefs). same is asked before anything is saved
// whether the group here is still the one shared last (was), and whether
// what would be saved is the version s (is). A group that follows a
// template, or holds a member to an account, has more here than its share
// says, and is never taken. What the share can't say stays: its folder
// rules, keys, accounts, note and masking. ErrNotTaken otherwise, with
// the group as it was.
func TakeShared(gid string, s SharedGroup, same func(was, is SharedGroup) bool) error {
	defer Hold()()
	all := Groups()
	i := slices.IndexFunc(all, func(g Group) bool { return g.ID == gid && !g.Auto && !g.Hidden })
	if i < 0 {
		return ErrNotTaken
	}
	old := all[i]
	if old.Template != "" || slices.ContainsFunc(old.Members, func(m string) bool {
		base, account := MemberAccount(m)
		return account != "" && !IsGroupRef(base)
	}) {
		return ErrNotTaken
	}
	was, err := publicOf(old)
	if err != nil {
		return err
	}
	to, ok := ownRefs(old)
	if !ok {
		return ErrNotTaken
	}
	if s, err = copied(s); err != nil {
		return err
	}
	s.Group.mapRefs(func(ref string) string {
		own, known := to(ref)
		ok = ok && known
		return own
	})
	s.Group.ID = gid
	if !ok {
		return ErrNotTaken
	}
	g, res, err := planShared(s, nil, true)
	if err != nil || !res.Replaced || folderRules(old) != folderRules(g) {
		return ErrNotTaken
	}
	if g.Note == "" {
		g.Note = old.Note
	}
	is, err := publicOf(g)
	if err != nil {
		return err
	}
	if !same(was, is) {
		return ErrNotTaken
	}
	return SaveGroup(g)
}

// folderRules are g's rules by folder, which its share leaves out, as text.
func folderRules(g Group) string {
	out, _ := json.Marshal(slices.DeleteFunc(slices.Clone(g.Rules), func(r Rule) bool { return !r.ByFolder() }))
	return string(out)
}

// ownRefs is what each name a share of group g gives a model, a pattern or
// a classifier (publicMember) is here: what g has under it, or, new to g,
// the one provider here that goes by it and serves the model. known is
// false where that can't be said. ok is false when two of g's own go by
// one name, so its share doesn't tell them apart.
func ownRefs(g Group) (to func(ref string) (own string, known bool), ok bool) {
	g, err := copied(g)
	if err != nil {
		return nil, false
	}
	names, ok := map[string]string{}, true
	g.Members, g.Match = ownMembers(g)
	g.mapRefs(func(ref string) string {
		if ref != "" {
			p := publicMember(ref)
			if own, had := names[p]; had && own != ref {
				ok = false
			}
			names[p] = ref
		}
		return ref
	})
	entries := providerEntries()
	to = func(ref string) (string, bool) {
		if own, had := names[ref]; had || ref == "" {
			return own, true
		}
		if scope, free := strings.CutPrefix(ref, FreePrefix); free {
			own, known := to(scope)
			return FreePrefix + own, known
		}
		if strings.HasPrefix(ref, RegexpPrefix) {
			return ref, !strings.HasPrefix(ref, RegexpPrefix+"^custom/")
		}
		pid, rest, cut := strings.Cut(ref, "/")
		if !cut || strings.Contains(pid, "*") || pid+"/" == GroupPrefix {
			return ref, true
		}
		var here []string
		for _, p := range All() {
			own := p.ID + "/" + rest
			if model, _ := memberEffortIn(entries, own); PublicProvider(p) == pid && (IsPattern(ref) || isModel(entries, model)) {
				here = append(here, own)
			}
		}
		if len(here) == 0 && pid != "custom" {
			return ref, true // none here goes by it: said as it is (Group.away)
		}
		if len(here) != 1 {
			return "", false
		}
		return here[0], true
	}
	return to, ok
}
