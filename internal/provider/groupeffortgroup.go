package provider

// A group in the group ("group/<id>") follows that group's reasoning: its
// models reason as the nested group, its members and its rules say. The
// user may instead set the member at one level of its own (tmr11235 on
// X: a 「跟随 <name> 组」 member could only be changed on the nested
// group's own card, for every group that uses it). Group.GroupEfforts
// keeps it by the member's id, so a version before it still routes to the
// member; membersFound fixes every model reached through that member at
// the level, as a model member typed "provider/model:low" is fixed, and
// the gateway asks each of them for it at the level its model has
// nearest. The nested group used on its own, or through another member,
// is unchanged: the level is the referencing group's, for that path.
//
// A member typed with the level ("group/fast:low", the CLI's models=) is
// kept as the member and its level here (SaveGroup). Several levels
// ("group/fast:low+high") are refused: the nested group says which
// levels its models take.

import (
	"fmt"
	"slices"
	"strings"
)

// GroupEffort is the level the group's member id, a group in it, is set at
// (Group.GroupEfforts): "" when it follows that group.
func (g Group) GroupEffort(id string) string { return g.GroupEfforts[id] }

// SetGroupEffort sets the group's member id, a group in it, at level; ""
// has it follow that group again.
func (g *Group) SetGroupEffort(id, level string) {
	g.GroupEfforts = renamedGroupEfforts(g.GroupEfforts, func(m string) string {
		if m == id {
			return ""
		}
		return m
	})
	if level != "" {
		if g.GroupEfforts == nil {
			g.GroupEfforts = map[string]string{}
		}
		g.GroupEfforts[id] = level
	}
}

// renamedGroupEfforts is efforts with each member as to spells it now,
// those it gives "" dropped; nil when none is left.
func renamedGroupEfforts(efforts map[string]string, to func(string) string) map[string]string {
	var out map[string]string
	for m, l := range efforts {
		if m = to(m); m == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[m] = l
	}
	return out
}

// groupEffortTyped splits a member typed with a level, when it is a group
// in the group ("group/fast:low"), into the member and the level; "" for
// any other member. Several levels are refused.
func groupEffortTyped(entries []Entry, id string) (member, level string, err error) {
	model, effort := memberEffortIn(entries, id)
	if effort == "" || !IsGroupRef(CanonicalRef(model)) {
		return "", "", nil
	}
	if strings.Contains(effort, "+") {
		return "", "", fmt.Errorf("%s is a group: it reasons at one level of its own or as it says, not among several (:%s)", model, effort)
	}
	return model, effort, nil
}

// cleanGroupEfforts keeps g.GroupEfforts to the groups in it as Members
// spells them, each at one level a member may be fixed at
// (MemberEfforts); an empty one, following the group, is left out, and a
// level magpie doesn't know is refused.
func cleanGroupEfforts(entries []Entry, g *Group) error {
	var err error
	levels := g.GroupEfforts
	g.GroupEfforts = renamedGroupEfforts(levels, func(m string) string {
		id := cleanMember(entries, strings.TrimSpace(m))
		l := strings.ToLower(strings.TrimSpace(levels[m]))
		if l == "" || !IsGroupRef(id) || !slices.Contains(g.Members, id) {
			return ""
		}
		if !slices.Contains(MemberEfforts, l) {
			err = fmt.Errorf("%s at %q: a group in the group is set at one of %s", id, l, strings.Join(MemberEfforts, ", "))
		}
		return id
	})
	for m, l := range g.GroupEfforts {
		g.GroupEfforts[m] = strings.ToLower(strings.TrimSpace(l))
	}
	return err
}
