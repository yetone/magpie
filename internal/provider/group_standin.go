package provider

import (
	"maps"
	"slices"
	"strings"
)

// PlanPattern is a pattern of a shared group, what it is here (Here) and
// how many models here that matches. One that takes its models from a
// provider this magpie hasn't (Gone: "custom/*", the sharer's own) is the
// same pattern of a provider the user has, or Shared as written, which
// matches nothing until such a provider is added; Picks are what it may be
// instead, the likeliest first.
type PlanPattern struct {
	Shared string        `json:"shared"`
	Here   string        `json:"here"`
	Models int           `json:"models"`
	Gone   bool          `json:"gone,omitempty"`
	Picks  []PatternPick `json:"picks,omitempty"`

	named []string // the models the group names of that provider
}

// PatternPick is a shared pattern taken from provider Provider here.
type PatternPick struct {
	Pattern  string `json:"pattern"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Icon     string `json:"icon,omitempty"`
	Models   int    `json:"models"`
	// Named is how many of the models the shared group names under the
	// provider that isn't here this one serves
	Named int `json:"named,omitempty"`
}

// patternScope is the provider pattern p takes its models from, as
// written, and p with another in its place; ok is false when it doesn't
// name one ("*/glm-*", a regular expression that doesn't begin with it).
func patternScope(p string) (pid string, with func(pid string) string, ok bool) {
	rest := strings.TrimPrefix(p, FreePrefix)
	rest = strings.TrimPrefix(rest, RegexpPrefix+"^")
	pid, tail, cut := strings.Cut(rest, "/")
	if !cut || pid == "" || Slug(pid) != pid || strings.HasPrefix(rest, RegexpPrefix) {
		return "", nil, false
	}
	head := strings.TrimSuffix(p, rest)
	return pid, func(pid string) string { return head + pid + "/" + tail }, true
}

// under is model ref of a provider that isn't here as provider pid here
// lists it, its effort with it: by the same id, or as the same model
// (AutoGroupOf); "" when pid has none.
func under(entries []Entry, pid, ref string) string {
	model, effort := memberEffortIn(entries, ref)
	was, id, ok := strings.Cut(model, "/")
	if !ok {
		return ""
	}
	same, like := AutoGroupOf(was, id), ""
	for _, e := range entries {
		if e.Group != "" || !strings.HasPrefix(e.ID, pid+"/") {
			continue
		}
		if e.ID == pid+"/"+id {
			return WithMemberEffort(e.ID, effort)
		}
		if like == "" && AutoGroupOf(pid, e.Model) == same {
			like = WithMemberEffort(e.ID, effort)
		}
	}
	return like
}

// namedUnder are the models g names of provider pid, a member, a weight,
// a rule's, each once.
func namedUnder(entries []Entry, g Group, pid string) []string {
	g, err := copied(g)
	if err != nil {
		return nil
	}
	var out []string
	g.mapRefs(func(ref string) string {
		if model, _ := memberEffortIn(entries, ref); strings.HasPrefix(model, pid+"/") && !IsPattern(ref) && !slices.Contains(out, model) {
			out = append(out, model)
		}
		return ref
	})
	return out
}

// replacedPatterns are the patterns of the user's group that importing g
// over it replaces, none when it isn't over one.
func replacedPatterns(g Group, over bool) []string {
	if over {
		for _, o := range Groups() {
			if o.ID == g.ID && !o.Auto && !o.Hidden {
				return o.Match
			}
		}
	}
	return nil
}

// planPatterns are the patterns of shared group g, its own (sharedModels),
// and what each is here: as written, or, when it takes its models from a
// provider this magpie hasn't, what use says when that is the same pattern
// of a provider here, or one the group replaced has (had).
func planPatterns(entries []Entry, g Group, use map[string]string, had []string) []PlanPattern {
	var out []PlanPattern
	here := All()
	_, match := sharedModels(g)
	for _, p := range match {
		pid, with, ok := patternScope(p)
		if !ok || slices.ContainsFunc(here, func(o Provider) bool { return o.ID == pid }) {
			out = append(out, PlanPattern{Shared: p, Here: p, Models: patternTakes(entries, p)})
			continue
		}
		one := PlanPattern{Shared: p, Here: p, Gone: true, named: namedUnder(entries, g, pid)}
		for _, o := range here {
			pick := PatternPick{Pattern: with(o.ID), Provider: o.ID, Name: o.Name, Icon: o.Icon}
			picked := use[p] == pick.Pattern
			if picked {
				one.Here = pick.Pattern
			}
			// one that is off is still the user's pick
			if pick.Models = patternTakes(entries, pick.Pattern); pick.Models == 0 && !picked {
				continue
			}
			for _, m := range one.named {
				if under(entries, o.ID, m) != "" {
					pick.Named++
				}
			}
			one.Picks = append(one.Picks, pick)
		}
		if to := use[p]; one.Here == p && to != p && slices.Contains(had, to) {
			// another computer's provider, as the group here has it
			if o, as, ok := patternScope(to); ok && as(pid) == p {
				one.Here = to
				one.Picks = append(one.Picks, PatternPick{Pattern: to, Provider: o, Name: o})
			}
		}
		one.Models = patternTakes(entries, one.Here)
		slices.SortStableFunc(one.Picks, func(a, b PatternPick) int { return b.Named - a.Named })
		out = append(out, one)
	}
	return out
}

// asImported are the patterns of shared group g as importing it with no
// pick of the user's makes them (WithPatterns), what the gallery counts:
// over the group here that has g's ID, if any.
func asImported(entries []Entry, g Group, kept map[string]string) []PlanPattern {
	if _, match := sharedModels(g); len(match) == 0 {
		return nil
	}
	over := g.ID != ""
	return planPatterns(entries, g, WithPatterns(SharedGroup{Group: g}, nil, kept, over), replacedPatterns(g, over))
}

// WithPatterns is use with each pattern of shared group s whose provider
// isn't here, that use says nothing of, made the one of a provider that is
// (NG_shiyu on X: "custom/*" matched nothing on the other computer): over
// the user's group, the pattern that one shares under this name
// (PublicGroup), or kept, what the user took it as when it was imported;
// else the one provider here that serves more than half of the models the
// group names of the missing one, when no other serves as many. With no
// such provider, or none of its models named, the pattern stays as
// written.
func WithPatterns(s SharedGroup, use, kept map[string]string, over bool) map[string]string {
	had := replacedPatterns(s.Group, over)
	kept = maps.Clone(kept)
	if kept == nil {
		kept = map[string]string{}
	}
	names := map[string]int{}
	for _, own := range had {
		names[publicMember(own)]++
	}
	for _, own := range had {
		if as := publicMember(own); names[as] == 1 && as != own {
			kept[as] = own
		}
	}
	out := map[string]string{}
	maps.Copy(out, use)
	for _, p := range planPatterns(providerEntries(), s.Group, kept, had) {
		if _, said := use[p.Shared]; said || !p.Gone {
			continue
		}
		if kept[p.Shared] == p.Here {
			out[p.Shared] = p.Here
			continue
		}
		if len(p.Picks) == 0 {
			continue
		}
		if best := p.Picks[0]; best.Named*2 > len(p.named) && (len(p.Picks) == 1 || p.Picks[1].Named < best.Named) {
			out[p.Shared] = best.Pattern
		}
	}
	return out
}

// standIns has g's patterns of a provider that isn't here be what plans
// (planPatterns) say, and is what a model g names under one of them is
// here: the one its provider's stand-in has, or would have, "" for a model
// of any other.
func (g *Group) standIns(entries []Entry, plans []PlanPattern) func(m string) string {
	to := map[string]string{} // pattern as shared → the provider in its stead
	for _, p := range plans {
		if p.Here == p.Shared {
			continue
		}
		to[p.Shared], _, _ = patternScope(p.Here)
		g.Match = cleanList(mapEach(g.Match, func(m string) string {
			if m == p.Shared {
				return p.Here
			}
			return m
		}))
	}
	return func(m string) string {
		model, effort := memberEffortIn(entries, m)
		_, id, ok := strings.Cut(model, "/")
		if !ok || IsPattern(m) {
			return ""
		}
		for _, p := range plans {
			pid := to[p.Shared]
			if pid == "" || !PatternMatches(p.Shared, model) {
				continue
			}
			if own := under(entries, pid, m); own != "" {
				return own
			}
			return WithMemberEffort(pid+"/"+id, effort)
		}
		return ""
	}
}

// PatternOf is pattern p with pid as the provider it takes its models
// from; p itself when it names none.
func PatternOf(p, pid string) string {
	if _, with, ok := patternScope(p); ok {
		return with(pid)
	}
	return p
}
