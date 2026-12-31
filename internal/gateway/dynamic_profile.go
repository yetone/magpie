package gateway

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Model capability profiler and live virtual-lanes compiler for Dynamic
// routing groups. What a model can do comes from Arena's leaderboards
// (catalog.Ability); one they don't have is guessed at from its maker's
// list price, reasoning and size. There is never a list of model names here.

const (
	// dynFrontierLine and dynWorkLine are the least ability a Frontier and a
	// Workhorse model has.
	dynFrontierLine = 0.72
	dynWorkLine     = 0.42
	// dynGuessMost is the most a guess from the price counts for beside
	// models that were measured: dear isn't proof of the best.
	dynGuessMost = 0.80

	dynFrontierOut = 10.0
	dynWorkOut     = 2.0
	dynTooDear     = 100.0
	dynLongContext = 200_000
)

// dynamicProfile is one model's inferred capability profile.
type dynamicProfile struct {
	Tier         string  // provider.DynamicTierFast / Workhorse / Frontier, by what it can do
	PriceTier    string  // the tier its price is of: what using it on less wastes
	Prior        float64 // continuous intrinsic capability prior in [0, 1]
	Measured     bool    // Prior is Arena's, by task in Ability; else guessed from the price
	Ability      catalog.ModelAbility
	MakerOut     float64 // USD per million output tokens (maker price preferred)
	ExtremePrice bool    // > dynTooDear: ultra-expensive deep-research/pro model
	Small        bool
	Tiny         bool
	KnownMaker   bool
	Reasoning    bool
	Context      int
	Vision       bool
	Free         bool
	Rate         float64
	Released     string
	NonChat      bool
}

// DynamicLaneLeader describes the current leading model in one virtual tier
// for the Routing page's group card and CLI inspection.
type DynamicLaneLeader struct {
	Tier     string  `json:"tier"`
	Model    string  `json:"model"` // provider/model or group/<id>
	Provider string  `json:"provider"`
	Name     string  `json:"name"`
	Icon     string  `json:"icon,omitempty"`
	Score    float64 `json:"score"`
	TTFTMs   int64   `json:"ttftMs,omitempty"`
	TPS      float64 `json:"tps,omitempty"`
	UsedPct  float64 `json:"usedPct,omitempty"`
	Free     bool    `json:"free,omitempty"`
	Resting  bool    `json:"resting,omitempty"`
	Health   float64 `json:"health"`
	Count    int     `json:"count"` // total models mapped into this tier
}

// DynamicLanesSnapshot is a Dynamic group's live virtual tier summary.
type DynamicLanesSnapshot struct {
	Goal      string             `json:"goal"`
	Floor     string             `json:"floor,omitempty"`
	Frontier  *DynamicLaneLeader `json:"frontier,omitempty"`
	Workhorse *DynamicLaneLeader `json:"workhorse,omitempty"`
	Fast      *DynamicLaneLeader `json:"fast,omitempty"`
	Counts    map[string]int     `json:"counts,omitempty"`
	Total     int                `json:"total"`
	At        time.Time          `json:"at"`
}

// abilityFor is how capable the model is at a task, in [0, 1]: at code for
// the work on code, at chat for a question, else overall.
func (pr dynamicProfile) abilityFor(task string) float64 {
	if !pr.Measured {
		return min(pr.Prior, dynGuessMost)
	}
	switch task {
	case dynTaskQA:
		return pr.Ability.Chat
	case dynTaskSimpleEdit, dynTaskCoding, dynTaskDebug, dynTaskArchitecture, dynTaskRefactor:
		return pr.Ability.Code
	}
	return pr.Ability.Overall
}

// tierLine is the least ability a model of a tier has.
func tierLine(tier string) float64 {
	switch tier {
	case provider.DynamicTierFrontier:
		return dynFrontierLine
	case provider.DynamicTierFast:
		return 0
	}
	return dynWorkLine
}

// measuredTier is the tier of a measured model. One known only from votes on
// chat answers is never Frontier: they say too little about agent work.
func measuredTier(a catalog.ModelAbility) string {
	switch {
	case a.Overall >= dynFrontierLine && !a.Rough:
		return provider.DynamicTierFrontier
	case a.Overall >= dynWorkLine:
		return provider.DynamicTierWorkhorse
	}
	return provider.DynamicTierFast
}

// profileModel builds the capability profile for (p, model) from Arena's
// scores, catalog metadata and pricing signals. entry may be nil when not in
// catalog.
func profileModel(p *provider.Provider, model string, entry *provider.Entry, set *settings.Settings, now time.Time) dynamicProfile {
	var pr dynamicProfile
	pr.NonChat = provider.IsNonChatModel(model)
	pr.Small, pr.Tiny = provider.ModelSize(model)
	if mp, ok := provider.MakerPrice(model); ok {
		pr.MakerOut, pr.KnownMaker = mp.Output, true
	} else if p != nil {
		if sp, ok := seatPriceOf(&candidate{p: *p, model: model}, set, now); ok && sp.out > 0 {
			pr.MakerOut = sp.out
		}
	}
	if pr.MakerOut > dynTooDear {
		pr.ExtremePrice = true
	}
	if entry != nil {
		pr.Context = entry.Context
		pr.Vision = entry.Images && (entry.ImageInput == nil || *entry.ImageInput)
		pr.Reasoning = entry.Reasoning || len(entry.Efforts) > 0
		pr.Released = entry.Released
		pr.Free = entry.Free
		pr.Rate = entry.Rate
	}
	if p != nil && !pr.Free {
		pr.Free = p.FreeModel(model)
	}
	// Continuous intrinsic capability prior in [0, 1], guessed from the price.
	var sPrice float64
	switch {
	case pr.MakerOut > 0:
		capped := math.Min(pr.MakerOut, 30.0)
		sPrice = clamp01(math.Log(math.Max(capped, 0.3)/0.3) / math.Log(30.0/0.3))
	case pr.Tiny:
		sPrice = 0.15
	case pr.Small:
		sPrice = 0.35
	case pr.Reasoning:
		sPrice = 0.65
	default:
		sPrice = 0.50
	}
	prior := sPrice
	if pr.Reasoning {
		prior += 0.08
	}
	if pr.KnownMaker {
		prior += 0.06
	}
	if pr.Released >= "2026-01-01" {
		prior += 0.04
	} else if pr.Released >= "2025-06-01" {
		prior += 0.02
	}
	if pr.Tiny {
		prior = math.Min(prior, 0.30)
	} else if pr.Small {
		prior = math.Min(prior, 0.55)
	}
	pr.Prior = clamp01(prior)

	// Virtual tier classification.
	switch {
	case !pr.Small && !pr.Tiny && !pr.ExtremePrice && (pr.MakerOut >= dynFrontierOut || pr.Prior >= dynFrontierLine):
		pr.Tier = provider.DynamicTierFrontier
	case !pr.Tiny && !pr.ExtremePrice && (pr.MakerOut >= dynWorkOut || (!pr.Small && pr.Prior >= dynWorkLine)):
		pr.Tier = provider.DynamicTierWorkhorse
	case pr.ExtremePrice:
		pr.Tier = provider.DynamicTierFrontier
	default:
		pr.Tier = provider.DynamicTierFast
	}
	pr.PriceTier = pr.Tier

	// Where the model was measured, that says what it can do.
	if a, ok := catalog.Ability(model); ok {
		pr.Ability, pr.Measured = a, true
		pr.Prior, pr.Tier = a.Overall, measuredTier(a)
	}
	return pr
}

// entryIndex builds a fast lookup map of provider/model → Entry.
func entryIndex() map[string]provider.Entry {
	entries := provider.Served()
	m := make(map[string]provider.Entry, len(entries))
	for _, e := range entries {
		if e.Group == "" {
			m[e.ID] = e
		}
	}
	return m
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// dynamicLaneCache caches dry-run DynamicLanesSnapshot briefly (5s) per group,
// invalidated by dynamicVersion so UI polls never recompute redundantly.
const dynamicLaneTTL = 5 * time.Second

type cachedLanes struct {
	ver  uint64
	sig  string
	at   time.Time
	snap *DynamicLanesSnapshot
}

var dynLaneCache = struct {
	sync.Mutex
	m map[string]cachedLanes
}{m: map[string]cachedLanes{}}

func groupPoolSig(g provider.Group) string {
	var b strings.Builder
	b.WriteString(g.Routing)
	b.WriteByte('|')
	b.WriteString(g.Dynamic.EffectiveGoal())
	b.WriteByte('|')
	b.WriteString(g.Dynamic.EffectiveFloor())
	for _, m := range g.Members {
		b.WriteByte(',')
		b.WriteString(m)
	}
	for _, o := range g.Off {
		b.WriteByte('!')
		b.WriteString(o)
	}
	for _, ex := range g.Exclude {
		b.WriteByte('-')
		b.WriteString(ex)
	}
	return b.String()
}

// DynamicLanesOf compiles a dry-run snapshot of g's live virtual lanes
// (Frontier / Workhorse / Fast) for the Routing page card and CLI output.
// It has zero side effects and returns nil for non-Dynamic groups.
func DynamicLanesOf(g provider.Group) *DynamicLanesSnapshot {
	if g.Routing != provider.Dynamic {
		return nil
	}
	now := dynamicClock()
	ver := dynamicVersion.Load()
	sig := groupPoolSig(g)
	if g.ID != "" {
		dynLaneCache.Lock()
		if c, ok := dynLaneCache.m[g.ID]; ok && c.ver == ver && c.sig == sig && now.Sub(c.at) < dynamicLaneTTL {
			dynLaneCache.Unlock()
			return c.snap
		}
		dynLaneCache.Unlock()
	}

	gLive := g.Live()
	ms := provider.MembersOf(gLive)
	snap := &DynamicLanesSnapshot{
		Goal:   g.Dynamic.EffectiveGoal(),
		Floor:  g.Dynamic.EffectiveFloor(),
		Counts: map[string]int{},
		At:     now,
	}
	if len(ms) == 0 {
		return snap
	}
	cs, pl := planGroupFor(gLive, ms, planFrom, planned{dry: true})
	if len(cs) == 0 {
		return snap
	}
	learned.look()
	speeds.look()
	set := settings.Ref()
	idx := entryIndex()
	units := groupDynamicUnits(gLive, cs, pl.order, idx, set, now)
	if len(units) == 0 {
		return snap
	}
	goal := g.Dynamic.EffectiveGoal()
	byTier := map[string][]DynamicLaneLeader{}
	for _, u := range units {
		// Score each unit for its own tier so each lane shows its best current leader.
		sc := scoreDynamicUnit(u, u.profile.Tier, "", goal, "", 1.5, "", 0, false, false, now)
		ttft, tps := speedOf(&u.head, now)
		used := 0.0
		if al, ok := u.head.allowance(); ok {
			used, _ = al.For(u.head.windowsModel(), now)
		}
		_, resting := u.head.resting()
		health, _, _, _, _ := dynamicHealth(u.head.p.ID, u.head.model, now)
		leader := DynamicLaneLeader{
			Tier:     u.profile.Tier,
			Model:    u.label,
			Provider: u.head.p.ID,
			Name:     u.head.p.Name,
			Icon:     u.head.p.Icon,
			Score:    math.Round(sc.Total*1000) / 1000,
			TTFTMs:   int64(math.Round(ttft)),
			TPS:      math.Round(tps*10) / 10,
			UsedPct:  math.Round(used*10) / 10,
			Free:     u.profile.Free,
			Resting:  resting,
			Health:   math.Round(health*1000) / 1000,
		}
		byTier[u.profile.Tier] = append(byTier[u.profile.Tier], leader)
		snap.Total++
	}
	pickBest := func(tier string) *DynamicLaneLeader {
		ls := byTier[tier]
		if len(ls) == 0 {
			return nil
		}
		slices.SortStableFunc(ls, func(a, b DynamicLaneLeader) int {
			if a.Resting != b.Resting {
				if a.Resting {
					return 1
				}
				return -1
			}
			return cmp.Compare(b.Score, a.Score)
		})
		best := ls[0]
		best.Count = len(ls)
		snap.Counts[tier] = len(ls)
		return &best
	}
	snap.Frontier = pickBest(provider.DynamicTierFrontier)
	snap.Workhorse = pickBest(provider.DynamicTierWorkhorse)
	snap.Fast = pickBest(provider.DynamicTierFast)

	if g.ID != "" {
		dynLaneCache.Lock()
		dynLaneCache.m[g.ID] = cachedLanes{ver: ver, sig: sig, at: now, snap: snap}
		dynLaneCache.Unlock()
	}
	return snap
}
