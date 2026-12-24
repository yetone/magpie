package catalog

import (
	"fmt"
	"slices"
	"strings"
)

// EffortRange is the reasoning levels a gateway key's requests may use
// (access.Key.EffortMin and EffortMax; Yi_timeL on X): from Min to Max in
// EffortRank's order, each end open when "". Thinking off is below every
// level, and Codex's persistent, for a day's work on one task, above them
// all, as is a word EffortRank doesn't know.
type EffortRange struct {
	Min, Max string
}

// CleanEffortRange is the range from lowest to highest, as a user or an
// agent names them: a level of EffortRank's, or a vendor's word for one
// (EffortAliases). "", any or open leaves an end open, and off or none is
// no lowest level at all.
func CleanEffortRange(lowest, highest string) (EffortRange, error) {
	var r EffortRange
	for _, e := range []struct {
		in, end string
		to      *string
	}{{lowest, "lowest", &r.Min}, {highest, "highest", &r.Max}} {
		v := strings.ToLower(strings.TrimSpace(e.in))
		switch v {
		case "", "any", "open":
			continue
		case "none", "off":
			if e.end == "lowest" {
				continue
			}
		}
		v = EffortLevel(v)
		if i := slices.Index(EffortRank, v); i <= 0 {
			return EffortRange{}, fmt.Errorf("the %s thinking level must be one of %s, or any, not %q", e.end, strings.Join(EffortRank[1:], ", "), e.in)
		}
		*e.to = v
	}
	if r.Min != "" && r.Max != "" && r.at(r.Min) > r.at(r.Max) {
		return EffortRange{}, fmt.Errorf("the lowest thinking level, %s, is above the highest, %s", r.Min, r.Max)
	}
	return r, nil
}

// Open is whether the range holds nothing back.
func (r EffortRange) Open() bool { return r.Min == "" && r.Max == "" }

// at is where a level is in EffortRank's order: after its last for a word
// it doesn't know, which no highest level lets through.
func (r EffortRange) at(level string) int {
	if i := slices.Index(EffortRank, EffortLevel(strings.ToLower(strings.TrimSpace(level)))); i >= 0 {
		return i
	}
	return len(EffortRank)
}

// Above is whether level is above the highest one.
func (r EffortRange) Above(level string) bool { return r.Max != "" && r.at(level) > r.at(r.Max) }

// Below is whether level, thinking off among them, is below the lowest one.
func (r EffortRange) Below(level string) bool { return r.Min != "" && r.at(level) < r.at(r.Min) }

// Holds is whether level is in the range.
func (r EffortRange) Holds(level string) bool { return !r.Above(level) && !r.Below(level) }

// Within is r inside outer, the range of the key that issued r's: never
// wider than it. Two that share no level leave the outer one's nearest.
func (r EffortRange) Within(outer EffortRange) EffortRange {
	if outer.Min != "" && (r.Min == "" || r.at(r.Min) < r.at(outer.Min)) {
		r.Min = outer.Min
	}
	if outer.Max != "" && (r.Max == "" || r.at(r.Max) > r.at(outer.Max)) {
		r.Max = outer.Max
	}
	if r.Min != "" && r.Max != "" && r.at(r.Min) > r.at(r.Max) {
		if r.Max == outer.Max {
			r.Min = r.Max
		} else {
			r.Max = r.Min
		}
	}
	return r
}

// Of are the levels, of a model's, that the range lets a request use, in
// their own order: those inside it. A model with none inside it keeps the
// one nearest that isn't above the highest (its strongest below the
// lowest), else its lowest. Thinking off isn't one of them where a lowest
// level is set, unless the model has nothing else.
func (r EffortRange) Of(levels []string) []string {
	if r.Open() || len(levels) == 0 {
		return levels
	}
	in := make([]string, 0, len(levels))
	under, least := "", ""
	for _, l := range levels {
		if r.Holds(l) {
			in = append(in, l)
			continue
		}
		if l == "none" {
			continue
		}
		if !r.Above(l) && (under == "" || r.at(l) > r.at(under)) {
			under = l
		}
		if least == "" || r.at(l) < r.at(least) {
			least = l
		}
	}
	switch {
	case len(in) > 0:
		return in
	case under != "":
		return []string{under}
	case least != "":
		return []string{least}
	}
	return levels // off alone
}

// Fit is the level a request asking for level goes at to a model of
// levels: level itself when the range holds it, the strongest the range
// lets it use for one above it, and the weakest for one below it, thinking
// off among those. The end of the range itself where the model's levels
// aren't known. "" stays "": what no level named means is the caller's.
func (r EffortRange) Fit(level string, levels []string) string {
	if r.Open() || level == "" {
		return level
	}
	of := r.Of(levels)
	if r.Holds(level) {
		if level == "none" || len(levels) == 0 || slices.Contains(of, level) || slices.Contains(of, NearestEffort(level, levels)) {
			return level // what the model has nearest it is in the range too
		}
		return NearestEffort(level, of)
	}
	if len(levels) == 0 {
		if r.Above(level) {
			return r.Max
		}
		return r.Min
	}
	best := ""
	for _, l := range of {
		if best == "" || r.Above(level) == (r.at(l) > r.at(best)) {
			best = l
		}
	}
	return best
}
