package provider

// A provider's models may be picked by pattern as well as by id
// (abcd___1 on Discord: "opencode 后续包含 glm 的模型都自动选中", every GLM
// OpenCode lists, those it lists later too). The patterns are a routing
// group's (groupmatch.go): a glob with "*", a regular expression after
// "re:", a "free:" rule, read by compileRule, so what one means is the
// same on a group and on a provider.
//
// They are kept beside the picks (Provider.Match), never written into
// them: what they match is worked out each time the provider is read,
// from the list it has now, so a model the vendor lists later is served
// and one it drops leaves without a save. Exposed is where every reader
// gets it — the gateway's lists and routing, agents' pickers, the routing
// groups (providerEntries) — and ChosenOf gives the ids for the few that
// read picks alone. A provider with no patterns is read exactly as before.

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// picking says p serves what the user picked: models by id (Models) or by
// pattern (Match). Without either it serves its vendor's list, or none
// after Select none.
func (p *Provider) picking() bool { return len(p.Models) > 0 || len(p.Match) > 0 }

// Picking is picking for another package: p serves its picks alone, not
// its vendor's list.
func (p *Provider) Picking() bool { return p.picking() }

// MatchedOf are the models of avail p's patterns match, in avail's order,
// those in picks left out: a pattern is matched against the model's
// "provider/model" id, as a routing group's is, and against its own id,
// so "*glm*", "glm-*" and "opencode-go/glm-*" all find OpenCode Go's
// glm-5.1. A free rule takes a model its catalog marks free (Entry.Free's
// word, catalog.Model's Free).
func (p *Provider) MatchedOf(avail []catalog.Model, picks []string) []string {
	if len(p.Match) == 0 || len(avail) == 0 {
		return nil
	}
	rules := make([]rule, 0, len(p.Match))
	for _, s := range p.Match {
		if r, err := compileRule(s); err == nil {
			rules = append(rules, r)
		}
	}
	if len(rules) == 0 {
		return nil
	}
	var out []string
	for _, m := range avail {
		if m.ID == "" || slices.Contains(picks, m.ID) || slices.Contains(out, m.ID) {
			continue
		}
		if slices.ContainsFunc(rules, func(r rule) bool { return p.ruleTakes(r, m) }) {
			out = append(out, m.ID)
		}
	}
	return out
}

// ruleTakes says r picks p's model m.
func (p *Provider) ruleTakes(r rule, m catalog.Model) bool {
	if r.free && !m.Free {
		return false
	}
	return r.ids.MatchString(p.ID+"/"+m.ID) || r.ids.MatchString(m.ID)
}

// ChosenOf is what the user chose of avail: the picks (PicksOf), then the
// models a pattern matches (MatchedOf). None when nothing is picked.
func (p *Provider) ChosenOf(avail []catalog.Model) []string {
	picks := p.PicksOf(avail)
	if len(p.Match) == 0 {
		return picks
	}
	return append(slices.Clone(picks), p.MatchedOf(avail, picks)...)
}

// cleanMatch is a provider's patterns as they are kept (CleanPattern):
// trimmed, each once, one magpie can't read or a model's id left out.
func cleanMatch(in []string) []string {
	var out []string
	for _, s := range in {
		c, err := CleanPattern(s)
		if err != nil || c == "" || slices.Contains(out, c) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// ProviderPatternModels are the models of avail, provider pid's list,
// one clean pattern matches, in the list's order, as its picks take them
// (MatchedOf): what the provider editor shows beside a pattern typed, of
// the list it holds. With none matched, meant is the pattern its writer
// most likely meant, and meantModels its models (PatternMeant's readings).
func ProviderPatternModels(pid string, avail []catalog.Model, pattern string) (models []string, meant string, meantModels []string) {
	return providerPatternModels(Provider{ID: pid}, avail, pattern)
}

func providerPatternModels(p Provider, avail []catalog.Model, pattern string) ([]string, string, []string) {
	q := p
	q.Match = []string{pattern}
	if ms := q.MatchedOf(avail, nil); len(ms) > 0 {
		return ms, "", nil
	}
	free, scope := "", pattern
	if s, ok := strings.CutPrefix(pattern, FreePrefix); ok {
		free, scope = FreePrefix, strings.TrimSpace(s)
	}
	for _, alt := range meantForms(scope) {
		alt = free + alt
		if alt == pattern {
			continue
		}
		if _, err := compileRule(alt); err != nil {
			continue
		}
		q.Match = []string{alt}
		if ms := q.MatchedOf(avail, nil); len(ms) > 0 {
			return nil, alt, ms
		}
	}
	return nil, "", nil
}
