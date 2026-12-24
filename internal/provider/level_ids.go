package provider

import (
	"cmp"
	"slices"
	"strings"
)

// A model's id may name the level it runs at, whatever a request asks
// beside it: a relay's gemini-4-argon-high (effort_variants.go),
// Antigravity's gemini-3.7-flash-high, Devin's swe-2-high. A gateway key
// held to a range of thinking levels (access.Key.EffortMax) is held to it
// there too.

// LevelInID is the level id names for itself on p, and the model it is of:
// one of a relay's or Antigravity's ids at a level, or an id p doesn't list
// that is a model it does list at one of that model's levels. Both are ""
// for any other id, gpt-5.1-codex-max among them.
func (p Provider) LevelInID(id string) (base, level string) {
	if x := p.relayFamilies(); x != nil {
		if own := x.member(id); own != "" && x.of[own] != own {
			f := x.by[x.of[own]]
			for _, l := range f.levels {
				if f.byLevel[l] == own {
					return f.id, l
				}
			}
			return "", ""
		}
	}
	switch p.ID {
	case "antigravity":
		base, level, _ = AntigravityBase(id)
		return base, level
	case "devin":
		base, level = DevinModelEffort(id)
	case "cursor":
		base, level = splitCursorID(id)
	default:
		i := strings.LastIndexByte(id, '-')
		if i <= 0 {
			return "", ""
		}
		base, level = id[:i], strings.ToLower(id[i+1:])
	}
	if level == "" || base == id || !slices.Contains(Levels, level) {
		return "", ""
	}
	// base as p lists it: by the id the user gave it (SetModelID), and in
	// the list's own case. The model listed by another id, its id at a
	// level was taken for one that names none.
	base = p.givenID(base)
	listed := ""
	for _, m := range p.Available() {
		switch {
		case strings.EqualFold(m.ID, id):
			return "", "" // a model of its own
		case m.ID == base, listed == "" && strings.EqualFold(m.ID, base):
			listed = m.ID
		}
	}
	if listed == "" || !slices.Contains(p.Efforts(listed), level) {
		return "", ""
	}
	return listed, level
}

// member is the id of x's families that id is, in whatever case it is
// written: a relay that ignores the case answers for it all the same. ""
// for one of none.
func (x *relayFamilies) member(id string) string {
	if x.of[id] != "" {
		return id
	}
	own := ""
	for m := range x.of {
		if strings.EqualFold(m, id) && (own == "" || m < own) {
			own = m
		}
	}
	return own
}

// LevelMember is id at the level fit gives for the one it names, handed it
// and the ones its model has: another of a relay's ids, or the model itself
// (LevelInID's base), which goes at the level its request names. An id that
// names no level, and one whose level fit leaves, is itself.
func (p Provider) LevelMember(id string, fit func(level string, levels []string) string) string {
	base, level := p.LevelInID(id)
	if level == "" || p.ID == "antigravity" { // the effort picks its variant (AntigravitySentID)
		return id
	}
	if x := p.relayFamilies(); x != nil && x.by[base] != nil && x.of[x.member(id)] == base {
		f := x.by[base]
		return cmp.Or(f.byLevel[fit(level, f.levels)], id)
	}
	if fit(level, p.Efforts(base)) == level {
		return id
	}
	return base
}

// FamilyDefaultLevel is the level a request that names none has p's model
// go at, where the model is a family of ids each at one: a relay's
// (relayFamily.def) or Antigravity's; "" for any other, and for one whose
// own id is listed beside them.
func (p Provider) FamilyDefaultLevel(model string) string {
	if p.ID == "antigravity" {
		vs, _ := AntigravityVariants(model)
		for _, l := range Levels {
			if vs[l] != "" && vs[l] == vs[""] {
				return l
			}
		}
		return ""
	}
	if f, ok := p.family(model); ok && !f.bare {
		return nearestEffort("medium", f.levels)
	}
	return ""
}
