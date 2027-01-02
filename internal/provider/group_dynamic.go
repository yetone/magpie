package provider

import (
	"fmt"
	"slices"
	"strings"
)

// Dynamic is a group's routing when magpie tiers its pool automatically and
// chooses each turn's model, effort and fallback chain from the group's
// classifier, session context, prompt cache warmth, allowance pace and live
// latency/health telemetry. Like Manual, it applies to routing groups only
// and suspends hand-authored rules while active (Group.Live).
const Dynamic = "dynamic"

// Dynamic routing goal presets and virtual model tiers.
const (
	DynamicGoalBalanced = "balanced"
	DynamicGoalQuality  = "quality"
	DynamicGoalSaver    = "saver"
	DynamicGoalSpeed    = "speed"

	DynamicTierFast      = "fast"
	DynamicTierWorkhorse = "workhorse"
	DynamicTierFrontier  = "frontier"
)

// DynamicGoals are the objective presets a Dynamic group accepts, in order.
var DynamicGoals = []string{DynamicGoalBalanced, DynamicGoalQuality, DynamicGoalSaver, DynamicGoalSpeed}

// DynamicTiers are the virtual capability tiers a Dynamic group classifies
// its pool into, lowest first.
var DynamicTiers = []string{DynamicTierFast, DynamicTierWorkhorse, DynamicTierFrontier}

// DynamicConfig holds the objective preset and guardrails of a group routed
// dynamically (Group.Routing == Dynamic). A nil pointer uses all defaults:
// Balanced goal, no floor, auto-escalation on, and side-call offload on.
type DynamicConfig struct {
	// Goal is the objective preset: "" or "balanced", "quality", "saver", "speed".
	Goal string `json:"goal,omitempty"`
	// Floor is the lowest tier main conversation turns may use:
	// "" (auto), "fast", "workhorse", or "frontier".
	Floor string `json:"floor,omitempty"`
	// NoEscalate disables automatic tier/effort promotion on stuck loops,
	// repeated errors, or user dissatisfaction signals.
	NoEscalate bool `json:"noEscalate,omitempty"`
	// NoOffload disables automatic offloading of compaction, titles,
	// predictions and lightweight side calls to Fast/LongContext models.
	NoOffload bool `json:"noOffload,omitempty"`
}

// EffectiveGoal is the normalized goal preset, defaulting to Balanced.
func (d *DynamicConfig) EffectiveGoal() string {
	if d == nil || d.Goal == "" {
		return DynamicGoalBalanced
	}
	return d.Goal
}

// EffectiveFloor is the minimum main-turn tier, or "" when unset.
func (d *DynamicConfig) EffectiveFloor() string {
	if d == nil {
		return ""
	}
	return d.Floor
}

// Escalates reports whether auto-escalation on stuck/hard turns is enabled.
func (d *DynamicConfig) Escalates() bool { return d == nil || !d.NoEscalate }

// Offloads reports whether side-call / compaction offloading is enabled.
func (d *DynamicConfig) Offloads() bool { return d == nil || !d.NoOffload }

// Clone returns an independent copy of d, or nil when d is nil.
func (d *DynamicConfig) Clone() *DynamicConfig {
	if d == nil {
		return nil
	}
	c := *d
	return &c
}

// cleanDynamic validates and normalizes a group's DynamicConfig.
func cleanDynamic(d *DynamicConfig) (*DynamicConfig, error) {
	if d == nil {
		return nil, nil
	}
	out := *d
	out.Goal = strings.ToLower(strings.TrimSpace(out.Goal))
	if out.Goal == "default" || out.Goal == "auto" {
		out.Goal = ""
	}
	if out.Goal != "" && !slices.Contains(DynamicGoals, out.Goal) {
		return nil, fmt.Errorf("Smart routing's goal is one of %s, not %q", strings.Join(DynamicGoals, ", "), d.Goal)
	}
	if out.Goal == DynamicGoalBalanced {
		out.Goal = ""
	}
	out.Floor = strings.ToLower(strings.TrimSpace(out.Floor))
	if out.Floor == "none" || out.Floor == "auto" {
		out.Floor = ""
	}
	if out.Floor != "" && !slices.Contains(DynamicTiers, out.Floor) {
		return nil, fmt.Errorf("Smart routing's floor is auto or one of %s, not %q", strings.Join(DynamicTiers, ", "), d.Floor)
	}
	if out.Goal == "" && out.Floor == "" && !out.NoEscalate && !out.NoOffload {
		return nil, nil
	}
	return &out, nil
}

// TierRank returns the ordinal rank of a dynamic tier: 0 fast, 1 workhorse,
// 2 frontier, -1 unknown.
func TierRank(tier string) int {
	return slices.Index(DynamicTiers, strings.ToLower(strings.TrimSpace(tier)))
}

// SuggestedClassifier picks the best available classifier for a Dynamic
// group (or any group that needs one): a decision API (Jev/System One) when
// enabled, else the cheapest fast non-reasoning model among entries. It never
// returns group/<excludeGroupID>.
func SuggestedClassifier(excludeGroupID string, members ...string) string {
	entries := providerEntries()
	self := ""
	if excludeGroupID != "" {
		self = GroupPrefix + strings.ToLower(strings.TrimSpace(excludeGroupID))
	}
	if ds := OfferedDeciders(nil); len(ds) > 0 {
		for _, d := range ds {
			if d.ID != self && classifierWhy(d.ID) == nil {
				return d.ID
			}
		}
	}
	if pick := pickClassifier(entries, members); pick != "" && pick != self {
		return pick
	}
	ms := ratedIn(entries)
	var pick *rated
	for i := range ms {
		m := &ms[i]
		if m.e.ID == self || m.tiny || classifierWhy(m.e.ID) != nil {
			continue
		}
		if m.out > 0 && !m.e.Reasoning {
			if pick == nil || m.out < pick.out {
				pick = m
			}
		}
	}
	if pick != nil {
		return pick.e.ID
	}
	for i := range ms {
		if ms[i].e.ID != self && classifierWhy(ms[i].e.ID) == nil {
			return ms[i].e.ID
		}
	}
	return ""
}

// IsNonChatModel reports whether a model id names a non-conversation model
// (embedding, rerank, image, TTS, speech, video, guard, etc.) that a
// dynamic wildcard pool should exclude from chat routing.
func IsNonChatModel(model string) bool {
	return nonChat.MatchString(strings.ToLower(model))
}

// ModelSize classifies a model id's size hints as small or tiny, matching
// the template profiler (sizeOf).
func ModelSize(model string) (small, tiny bool) { return sizeOf(model) }

// classifierCycle checks that none of g's classifiers is a group that
// reaches g through its members or classifiers, which would loop forever.
func classifierCycle(entries []Entry, all []Group, g Group) error {
	if g.ID == "" {
		return nil
	}
	for _, cl := range g.Classifiers() {
		gid, ok := strings.CutPrefix(cl, GroupPrefix)
		if !ok {
			continue
		}
		if gid == g.ID {
			return fmt.Errorf("%s can't be its own classifier: asking it would ask it again", g.Name)
		}
		sub, ok := linkedSub(entries, all, gid)
		if !ok {
			continue
		}
		if sub.ID == g.ID {
			return fmt.Errorf("%s can't be its own classifier: asking it would ask it again", g.Name)
		}
		if path := classifierWayTo(entries, all, sub, g.ID, []string{g.ID}); path != nil {
			return fmt.Errorf("%s can't classify with %s: %s leads back to %s (%s)",
				g.Name, sub.Name, sub.Name, g.Name, strings.Join(append([]string{sub.ID}, path...), " → "))
		}
	}
	return nil
}

func classifierWayTo(entries []Entry, all []Group, g Group, target string, seen []string) []string {
	if slices.Contains(seen, g.ID) {
		return nil
	}
	nextSeen := append(slices.Clone(seen), g.ID)
	refs := make([]string, 0, len(g.Members)+len(g.Classifiers()))
	refs = append(refs, g.Members...)
	refs = append(refs, g.Classifiers()...)
	for _, ref := range refs {
		gid, ok := strings.CutPrefix(ref, GroupPrefix)
		if !ok {
			continue
		}
		if gid == target {
			return []string{target}
		}
		sub, ok := linkedSub(entries, all, gid)
		if !ok {
			continue
		}
		if sub.ID == target {
			return []string{target}
		}
		if way := classifierWayTo(entries, all, sub, target, nextSeen); way != nil {
			return append([]string{sub.ID}, way...)
		}
	}
	return nil
}
