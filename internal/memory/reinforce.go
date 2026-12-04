package memory

import (
	"math"
	"slices"
	"time"
)

// Reinforcement: a memory that searches keep returning, that a later save
// or conversation says again, or that the tidy keeps as the one kept, is
// worth more room in the digest than one nothing came back to (#8875,
// ApocalypseYun on X, after claude-mem's reinforcement_dates). Each such
// event notes its day in Reinforced, once a day however often it comes,
// the last keepReinforced days kept. It is kept in meta.json beside Used
// and Uses, so a search never rewrites a memory's file, and it is no
// change a sync pushes (Bundle.Hash).

// keepReinforced is how many days reinforced a memory keeps, the oldest
// dropped first.
const keepReinforced = 60

// halfLife is how long, in days, until a day reinforced counts half: what
// came back last month counts more than what came back last year, so a
// new preference isn't buried under a popular fact nothing returns now.
const halfLife = 30.0

// localDay is t's local day as kept in Reinforced.
func localDay(t time.Time) string { return t.In(time.Local).Format(time.DateOnly) }

// reinforce notes that m was confirmed at t: its day joins Reinforced once.
// A memory reinforced for the first time that searches returned before
// days were kept starts from that count (Prior, as of when it was last
// returned), so an upgrade doesn't put the most used ones last.
func reinforce(m *Memory, t time.Time) {
	if len(m.Reinforced) == 0 && m.Prior == 0 && m.Uses > 0 {
		m.Prior, m.PriorAt = min(m.Uses, keepReinforced), m.Used
	}
	m.Reinforced = addDays(m.Reinforced, localDay(t))
}

// addDays is days with more added, each once, in order, the last
// keepReinforced kept.
func addDays(days []string, more ...string) []string {
	out := slices.Clone(days)
	for _, d := range more {
		if d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	slices.Sort(out)
	if len(out) > keepReinforced {
		out = out[len(out)-keepReinforced:]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// passOn gives into what from was reinforced and used, as a merge or a
// promotion keeps one memory for several.
func passOn(into, from *Memory) {
	ip, iat := priorOf(into)
	fp, fat := priorOf(from)
	if fat.After(iat) {
		iat = fat
	}
	into.Prior, into.PriorAt = min(ip+fp, keepReinforced), iat
	if into.Prior == 0 {
		into.PriorAt = time.Time{}
	}
	into.Reinforced = addDays(into.Reinforced, from.Reinforced...)
	if from.Used.After(into.Used) {
		into.Used = from.Used
	}
	into.Uses += from.Uses
}

// priorOf is the count m starts from and when: Prior once days are kept,
// else what searches returned it (Uses, when last Used).
func priorOf(m *Memory) (int, time.Time) {
	if len(m.Reinforced) == 0 && m.Prior == 0 {
		return min(m.Uses, keepReinforced), m.Used
	}
	return m.Prior, m.PriorAt
}

// weigh is what a day reinforced counts at t: 1 that day, half after
// halfLife days.
func weigh(day time.Time, t time.Time) float64 {
	age := t.Sub(day).Hours() / 24
	if age < 0 {
		age = 0
	}
	return math.Exp2(-age / halfLife)
}

// Strength is how strongly m is held at t: each day it was reinforced,
// and the day it last changed, counted by weigh, plus the count it
// started from. A memory just saved counts 1, one returned on ten days
// this month about 8, one returned on fifty days half a year ago under 1.
func Strength(m *Memory, t time.Time) float64 {
	s := 0.0
	seen := false
	changed := localDay(m.Updated)
	for _, d := range m.Reinforced {
		at, err := time.ParseInLocation(time.DateOnly, d, time.Local)
		if err != nil {
			continue
		}
		s += weigh(at, t)
		seen = seen || d == changed
	}
	if !seen && !m.Updated.IsZero() {
		s += weigh(m.Updated, t)
	}
	if p, at := priorOf(m); p > 0 {
		s += float64(p) * weigh(at, t)
	}
	return s
}
