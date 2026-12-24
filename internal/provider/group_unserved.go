package provider

import (
	"cmp"
	"slices"
	"strings"
	"sync"
)

// Why a routing group of the user's is not offered to an agent
// (UnservedGroup.Why). The GUI says each in the page's language.
const (
	WhyGroupOff       = "switched off on the Routing page"
	WhyGroupUnticked  = "its models are unticked in their providers' model lists"
	WhyGroupTurnedOff = "its models are turned off for every request"
	WhyGroupNoServer  = "no provider serves its models now"
	WhyGroupAgentCant = "this agent can't use its models"
	WhyGroupKept      = "its models are kept to other agents"
	// the three below the gateway serves: only the agent's lists leave
	// it out, and picking it puts it back in them (ShowFor)
	WhyGroupNarrowed  = "this agent is shown other providers and groups only"
	WhyGroupNotPicked = "not picked for this agent, which is shown only the models picked for it"
	WhyGroupTakenOut  = "taken out of this agent's model list"
)

// UnservedGroup is a routing group of the user's that an agent's lists
// may not offer, and why: its picker shows one it lacks all the same, so
// that a group is never gone from it without a word (@CHENGJIAHEGOXIS on
// X: DeepSeek-API-Agents, on on the Routing page, was in no section of
// Codex's picker).
type UnservedGroup struct {
	// Ref is the id agents are given the group by (Group.Ref): group/<id>,
	// or a found group's auto/<model> when the user saved it as theirs,
	// as the agent's lists name it, so a picker that offers it knows it
	// (#9362) and ShowFor puts that id back in them
	Ref   string
	Name  string   // as the user named it
	Icons []string // its members' providers' icons, each once
	// Why is one of the Why… words, "" for a group the agent's lists
	// offer
	Why string
}

// Pickable reports whether the gateway serves the group, which only the
// agent's own lists leave out: picked, it is put back in them (ShowFor).
func (u UnservedGroup) Pickable() bool {
	return u.Why == WhyGroupNarrowed || u.Why == WhyGroupNotPicked || u.Why == WhyGroupTakenOut
}

// UnservedGroups are the user's own routing groups, in the Routing page's
// order, each with why agent's lists (CatalogFor) leave it out, "" for
// one they offer. A group magpie found is left out of these, as is one
// the user removed, one that answers System One alone (DecisionGroup),
// and every group while the user's groups aren't served (Groups has none
// then).
func UnservedGroups(agent string) []UnservedGroup {
	entries := providerEntries()
	all := sharedGroupsIn(entries)
	if !slices.ContainsFunc(all, func(g Group) bool { return !g.Auto && !g.Hidden }) {
		return nil
	}
	c := catalogKept(agent) // only read: no copy of the lists
	shown, hidden := c.shown, c.hidden
	in := func(list []Entry, gid string) (Entry, bool) {
		i := slices.IndexFunc(list, func(e Entry) bool { return e.Group == gid })
		if i < 0 {
			return Entry{}, false
		}
		return list[i], true
	}
	// read only for a group the agent's lists keep out
	listed := sync.OnceValue(func() []Entry { l, _ := ListedFor(agent); return l })
	_, only := PickedModels(agent)
	bars := KeptFrom(agent) // OnlyAgents
	var (
		find entryOf
		off  func(pid, model string) bool
	)
	var out []UnservedGroup
	for _, g := range all {
		if g.Auto || g.Hidden {
			continue
		}
		u := UnservedGroup{Ref: g.Ref(), Name: g.Name}
		if e, ok := in(shown, g.ID); ok {
			u.Icons = e.Icons
			out = append(out, u)
			continue
		}
		if e, ok := in(hidden, g.ID); ok {
			u.Icons = e.Icons
			switch {
			case bars != nil && bars(e):
				u.Why = WhyGroupKept
			case !slices.ContainsFunc(listed(), func(x Entry) bool { return x.Group == g.ID }):
				u.Why = WhyGroupNarrowed
			case only:
				u.Why = WhyGroupNotPicked
			default:
				u.Why = WhyGroupTakenOut
			}
			out = append(out, u)
			continue
		}
		if find == nil {
			find = entriesBy(entries)
			off = disabledNow()
		}
		u.Icons, u.Why = whyUnserved(entries, find, off, all, g)
		if u.Why == "" {
			continue // a decision group: no agent's conversation
		}
		out = append(out, u)
	}
	return out
}

// whyUnserved is why g, of the user's, has no entry in the catalog, and
// the icons of the providers its members name: "" when it is a decision
// group, which answers System One and is offered to no agent.
func whyUnserved(entries []Entry, find entryOf, off func(pid, model string) bool, all []Group, g Group) (icons []string, why string) {
	if g.Disabled {
		why = WhyGroupOff
	}
	if ms := membersFound(entries, find, all, g, off, nil); len(ms) > 0 {
		if DecisionGroup(ms) {
			return nil, ""
		}
		for _, m := range ms {
			if !slices.Contains(icons, m.Provider.Icon) {
				icons = append(icons, m.Provider.Icon)
			}
		}
		return icons, cmp.Or(why, WhyGroupNoServer)
	}
	unticked, turnedOff := false, false
	found, makers := 0, 0
	for _, id := range g.routes() {
		if IsGroupRef(id) {
			continue
		}
		model, _ := memberEffortIn(entries, id)
		var p Provider
		var m string
		var ok bool
		if pid, mod, hasSlash := strings.Cut(model, "/"); hasSlash {
			if j := find(pid, mod); j >= 0 && entries[j].ID == model {
				e := &entries[j]
				p, m, ok = *e.Provider, e.Model, true
			}
		}
		if !ok {
			p, m, ok = resolveIn(entries, model)
		}
		if !ok {
			continue
		}
		if !slices.Contains(icons, p.Icon) {
			icons = append(icons, p.Icon)
		}
		// a group of models that hold no conversation (image, video,
		// embedding, rerank and audio ones) is for their own routes,
		// offered to no agent's conversation (noChatIn)
		if found++; noChatIn(entries, find, p, m) != "" {
			makers++
			continue
		}
		// a model turned off is in no provider's entries, so it reads as
		// unticked too: asked first
		switch {
		case off(p.ID, m) || find(p.ID, m) < 0 && offAsListed(off, p, m):
			turnedOff = true
		case unpicked(find, p, listedSpelling(entries, p.ID, m)):
			unticked = true
		}
	}
	switch {
	case why != "":
	case found > 0 && makers == found:
		return nil, ""
	case turnedOff:
		why = WhyGroupTurnedOff
	case unticked:
		why = WhyGroupUnticked
	default:
		why = WhyGroupNoServer
	}
	return icons, why
}
