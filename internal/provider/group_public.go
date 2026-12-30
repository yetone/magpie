package provider

import (
	"slices"
	"strings"
)

// PublicGroup is group id as ShareGroup shares it, for a link anyone can
// open on usemagpie.ai (internal/groupshare): a provider the user added
// themselves (a relay, an endpoint of their own) goes by "custom", as the
// usage stats name it (stats providerLabel), so the page never names the
// user's relay or what they called it. Its model ids stay: they are what
// another magpie matches the same model by (memberHere's AutoGroupOf). A
// built-in, a preset or a subscription goes by its built-in id. Its note
// stays here: what the page says of it is the share's description.
func PublicGroup(id string) (SharedGroup, error) {
	s, err := sharedGroup(id)
	s.Group.Note = ""
	s.Group.mapRefs(publicMember)
	return s, err
}

// publicOf is group g as PublicGroup shares it.
func publicOf(g Group) (SharedGroup, error) {
	s, err := sharedOf(g)
	s.Group.mapRefs(publicMember)
	return s, err
}

// Publicly is s, a shared group as usemagpie.ai has it, as PublicGroup
// names it now: a magpie before NG_shiyu's report named the user's own
// provider in the weights, limits and so on of a pattern's models, and a
// share made then still does until it is updated. The names alone are no
// difference between two copies of one group.
func Publicly(s SharedGroup) (SharedGroup, error) {
	s, err := copied(s)
	s.Group.mapRefs(publicMember)
	return s, err
}

// mapRefs names every model, pattern and classifier g has as to names it.
// A pattern's models are named in all fields but Members, so each field is
// named over itself, not only for the members (NG_shiyu on X: a weight of
// a pattern's model named the provider as its user had).
func (g *Group) mapRefs(to func(string) string) {
	for _, list := range []*[]string{&g.Members, &g.Match, &g.Fast, &g.Ultra, &g.Standard, &g.Off, &g.RuleOnly, &g.Placed, &g.Exclude} {
		*list = cleanList(mapEach(*list, to))
	}
	for i := range g.Rules {
		g.Rules[i].MapUses(to)
	}
	g.Pick, g.Review = to(g.Pick), to(g.Review)
	g.renameWeights(to)
	g.Caps, g.EffortMaps, g.GroupEfforts = renamedWeights(g.Caps, to), renamedEffortMaps(g.EffortMaps, to), renamedGroupEfforts(g.GroupEfforts, to)
	g.MapClassifiers(to)
}

// publicMember is member, pattern or classifier ref with its provider as
// PublicProvider names it; a group as it is, and so a provider this magpie
// hasn't by a built-in id, any other "custom". A free pattern, and a
// regular expression that begins with its provider ("re:^mine/"), are
// named over what follows; any other expression stays as typed.
func publicMember(ref string) string {
	if scope, ok := strings.CutPrefix(strings.TrimSpace(ref), FreePrefix); ok {
		return FreePrefix + publicMember(scope)
	}
	if scope, ok := strings.CutPrefix(strings.TrimSpace(ref), RegexpPrefix); ok {
		id, anchored := strings.CutPrefix(scope, "^")
		if pid, _, ok := strings.Cut(id, "/"); !anchored || !ok || Slug(pid) != pid {
			return ref
		}
		return RegexpPrefix + "^" + publicMember(id)
	}
	pid, rest, ok := strings.Cut(strings.TrimSpace(ref), "/")
	if !ok || pid+"/" == GroupPrefix {
		return ref
	}
	p, err := Find(pid)
	if err != nil || p.ID != pid {
		// not here: another computer's (Group.away), or one removed since
		if strings.Contains(pid, "*") || slices.Contains(accountIDs, pid) || Preset(pid) != nil || Movable(pid) {
			return ref
		}
		return "custom/" + rest
	}
	return PublicProvider(*p) + "/" + rest
}

// PublicProvider is p's id as a page anyone reads names it: nothing the
// user typed. A plugin's provider Discover lists, a subscription, a
// preset go by their built-in ids; any other is "custom".
func PublicProvider(p Provider) string {
	switch {
	case p.IsPlugin():
		if id := p.PluginProvider(); Movable(id) || Preset(id) != nil {
			return id
		}
	case p.Account != nil:
		return p.Account.Agent
	case p.Preset != "":
		if d := Preset(p.Preset); d != nil {
			return d.ID
		}
	}
	return "custom"
}
