package gateway

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
	"github.com/yetone/magpie/internal/settings"
)

// Dynamic routing engine (Group.Routing == provider.Dynamic):
// combines semantic turn classification, session evolution (auto-escalation
// and in-turn locking), side-call offloading, live telemetry, quota pace,
// and prompt-cache-aware hysteresis to pick (Model, Effort, Fallback chain).

var dynamicClock = time.Now

// DynamicDecision is the explainable record attached to Route and SessionRoute
// whenever a Dynamic routing group handles a request.
type DynamicDecision struct {
	Goal               string             `json:"goal"`
	Floor              string             `json:"floor,omitempty"`
	Phase              string             `json:"phase"` // main, offload_compact, offload_side, offload_subagent, within_turn, outgrown, strict
	Task               string             `json:"task,omitempty"`
	Difficulty         float64            `json:"difficulty,omitempty"` // 0–3
	TargetTier         string             `json:"targetTier,omitempty"`
	PickedTier         string             `json:"pickedTier,omitempty"`
	PickedModel        string             `json:"pickedModel,omitempty"`
	PickedEffort       string             `json:"pickedEffort,omitempty"`
	Escalated          bool               `json:"escalated,omitempty"`
	EscalateWhy        string             `json:"escalateWhy,omitempty"` // loop, classifier, retry, outgrown
	CacheKept          bool               `json:"cacheKept,omitempty"`
	CacheTokens        int                `json:"cacheTokens,omitempty"`
	Probe              bool               `json:"probe,omitempty"` // picked to have its speed measured (dynamicProbe)
	ClassifierBy       string             `json:"classifierBy,omitempty"`
	ClassifierVia      string             `json:"classifierVia,omitempty"`
	ClassifierMs       int                `json:"classifierMs,omitempty"`
	ClassifierCached   bool               `json:"classifierCached,omitempty"`
	ClassifierFallback bool               `json:"classifierFallback,omitempty"`
	ClassifierError    string             `json:"classifierError,omitempty"`
	Top                []DynamicCandidate `json:"top,omitempty"`
}

// DynamicCandidate is one candidate unit's score breakdown shown in trace details.
type DynamicCandidate struct {
	Model   string  `json:"model"`
	Tier    string  `json:"tier"`
	Total   float64 `json:"total"`
	Quality float64 `json:"quality"`
	Speed   float64 `json:"speed"`
	Cost    float64 `json:"cost"`
	Health  float64 `json:"health"`
	Cache   float64 `json:"cache,omitempty"`
	// Learned is the part of Quality the user's own turns added or took off
	// (learnedFit).
	Learned float64 `json:"learned,omitempty"`
}

type dynamicSession struct {
	turn        int
	unitKey     string // winning logical model/unit key
	modelLabel  string // provider/model or group/<id>
	tier        string
	effort      string
	wanted      string
	task        string
	difficulty  float64
	lastOutcome string // "", "ok", "loop", "aborted", "error"
	byProvider  string // who answered last, after any failover
	byModel     string
	loopedUnit  string // unit that hit failLoop on previous turn
	probed      bool   // unitKey was picked to have its speed measured
	at          time.Time
}

var dynSessions = struct {
	sync.Mutex
	m map[string]dynamicSession // ruleKey → session state
}{m: map[string]dynamicSession{}}

const dynSessionsMax = 512

func forgetDynamicSessions() {
	dynSessions.Lock()
	dynSessions.m = map[string]dynamicSession{}
	dynSessions.Unlock()
}

// dynamicUnit is one logical model (or nested group) in the candidate pool,
// grouping all its underlying accounts/keys in their planned order.
type dynamicUnit struct {
	key        string // unit key: "group/<subID>" for nested group, else provider/model[:effort]
	label      string // display label: "group/<subID>" or provider/model
	providerID string
	head       candidate
	idxs       []int       // indexes into cands & pl.order, in their planned order
	served     [][2]string // each of those's provider and model
	profile    dynamicProfile
	awake      bool
	free       bool
	usedPct    float64
	pace       float64
	hasAllow   bool
	outPrice   float64
}

func unitKeyOf(c candidate, w Weighed) (key, label string) {
	if len(w.Via) > 0 {
		id := provider.GroupPrefix + w.Via[0]
		return id, id
	}
	lbl := c.p.ID + "/" + c.model
	return provider.WithMemberEffort(lbl, c.effort), lbl
}

// groupDynamicUnits partitions cands (with matching pl.order) into logical
// scoring units, filtering non-chat models matched by wildcards when chat
// models exist.
func groupDynamicUnits(g provider.Group, cs []candidate, order []Weighed, entries map[string]provider.Entry, set *settings.Settings, now time.Time) []dynamicUnit {
	matchedSet := map[string]bool{}
	for _, m := range g.Matched {
		matchedSet[m] = true
	}
	pos := map[string]int{}
	var units []dynamicUnit
	for i := range cs {
		if i >= len(order) {
			break
		}
		c, w := cs[i], order[i]
		key, lbl := unitKeyOf(c, w)
		// Exclude non-chat models brought in by wildcard patterns ("*").
		if matchedSet[c.p.ID+"/"+c.model] && provider.IsNonChatModel(c.model) {
			continue
		}
		if idx, ok := pos[key]; ok {
			u := &units[idx]
			u.idxs = append(u.idxs, i)
			u.served = append(u.served, [2]string{c.p.ID, c.model})
			if !u.awake {
				if c.takesNow() {
					u.awake, u.head = true, c
				}
			}
			continue
		}
		var ent *provider.Entry
		if e, ok := entries[c.p.ID+"/"+c.model]; ok {
			eCopy := e
			ent = &eCopy
		}
		prof := profileModel(&c.p, c.model, ent, set, now)
		u := dynamicUnit{
			key:        key,
			label:      lbl,
			providerID: c.p.ID,
			head:       c,
			idxs:       []int{i},
			served:     [][2]string{{c.p.ID, c.model}},
			profile:    prof,
			awake:      c.takesNow(),
			free:       prof.Free,
		}
		if al, ok := c.allowance(); ok {
			u.hasAllow = true
			u.usedPct, _ = al.For(c.windowsModel(), now)
			u.pace, _ = al.Pace(c.windowsModel(), now)
		}
		if sp, ok := seatPriceOf(&c, set, now); ok && sp.out > 0 {
			u.outPrice = sp.out
		} else {
			u.outPrice = prof.MakerOut
		}
		pos[key] = len(units)
		units = append(units, u)
	}
	// If every candidate was filtered as non-chat (unlikely), keep all so we never return empty.
	if len(units) == 0 && len(cs) > 0 {
		for i := range cs {
			if i >= len(order) {
				break
			}
			c, w := cs[i], order[i]
			key, lbl := unitKeyOf(c, w)
			if idx, ok := pos[key]; ok {
				units[idx].idxs = append(units[idx].idxs, i)
				units[idx].served = append(units[idx].served, [2]string{c.p.ID, c.model})
				continue
			}
			prof := profileModel(&c.p, c.model, nil, set, now)
			pos[key] = len(units)
			units = append(units, dynamicUnit{
				key: key, label: lbl, providerID: c.p.ID, head: c, idxs: []int{i}, served: [][2]string{{c.p.ID, c.model}},
				profile: prof, awake: c.takesNow(), free: prof.Free, outPrice: prof.MakerOut,
			})
		}
	}
	return units
}

type dynWeights struct {
	wQ, wS, wC, wH, hCache float64
}

func weightsForGoal(goal string) dynWeights {
	switch goal {
	case provider.DynamicGoalQuality:
		return dynWeights{wQ: 0.60, wS: 0.10, wC: 0.05, wH: 0.25, hCache: 0.22}
	case provider.DynamicGoalSaver:
		return dynWeights{wQ: 0.25, wS: 0.10, wC: 0.45, wH: 0.20, hCache: 0.32}
	case provider.DynamicGoalSpeed:
		return dynWeights{wQ: 0.25, wS: 0.45, wC: 0.10, wH: 0.20, hCache: 0.25}
	default: // balanced
		return dynWeights{wQ: 0.40, wS: 0.20, wC: 0.20, wH: 0.20, hCache: 0.28}
	}
}

// fitScore is how well a model suits a turn that asks for targetTier, in
// [0, 1]: whether it is good enough for the task, and whether its price is
// wasted on it.
func fitScore(pr dynamicProfile, task, targetTier, goal string, difficulty float64) float64 {
	have, need := pr.abilityFor(task), tierLine(targetTier)
	inTier := func(ability float64) float64 {
		if targetTier == provider.DynamicTierFrontier {
			// hard work: the better the model, the better the answer
			return 0.40 + 0.60*ability
		}
		return 0.85 + 0.15*ability
	}
	rank := func(tier string) int {
		if r := provider.TierRank(tier); r >= 0 {
			return r
		}
		return 1
	}
	s := inTier(have)
	switch short := rank(targetTier) - rank(pr.Tier); {
	case pr.Measured && have < need:
		// Falls with every point short, so one just under the line is close
		// behind one just over it.
		steep := 3.5
		switch goal {
		case provider.DynamicGoalQuality:
			steep = 4.5
		case provider.DynamicGoalSaver:
			steep = 1.9
		case provider.DynamicGoalSpeed:
			steep = 2.2
		}
		s = math.Max(0.05, inTier(need)-steep*(need-have))
	case !pr.Measured && short == 1:
		// A guess tells the tier and no more.
		switch goal {
		case provider.DynamicGoalQuality:
			s = 0.15
		case provider.DynamicGoalSaver:
			s = 0.55
		case provider.DynamicGoalSpeed:
			s = 0.50
		default:
			s = 0.30
		}
	case !pr.Measured && short > 1:
		s = 0.05
	}
	if over := rank(pr.PriceTier) - rank(targetTier); over > 0 {
		// Dearer than the turn is worth (+1 or +2 tiers).
		waste := 0.70
		switch goal {
		case provider.DynamicGoalQuality:
			waste = 0.95
		case provider.DynamicGoalSaver:
			waste = 0.35
		case provider.DynamicGoalSpeed:
			waste = 0.60
		}
		if over > 1 {
			waste *= 0.85
		}
		s = math.Min(s, waste)
	}
	if pr.ExtremePrice && difficulty < 2.8 {
		s = math.Max(0.05, s-0.50)
	}
	return clamp01(s)
}

func costScore(u dynamicUnit) float64 {
	if u.free {
		return 1.0
	}
	if u.hasAllow {
		switch {
		case u.usedPct >= routes.UsedShare:
			return 0.05
		case u.usedPct >= routes.LowShare:
			return 0.25
		default:
			// Higher pace (more left per hour until reset) scores higher so
			// soon-expiring allowance is spent first.
			normPace := clamp01(u.pace / (provider.FreshPace * 4.0))
			rateFactor := 1.0
			if u.profile.Rate > 0 && u.profile.Rate < 1.0 {
				rateFactor = 1.0 + (1.0-u.profile.Rate)*0.15
			}
			return clamp01((0.45 + 0.50*normPace) * rateFactor)
		}
	}
	if u.outPrice > 0 {
		return clamp01(1.0 - math.Log(math.Max(u.outPrice, 0.3)/0.3)/math.Log(30.0/0.3)*0.85)
	}
	return 0.55
}

func scoreDynamicUnit(u dynamicUnit, targetTier, floor, goal, task string, difficulty float64, warmKey string, warmTokens int, allowCache bool, loopedPenalty bool, now time.Time) DynamicCandidate {
	w := weightsForGoal(goal)
	fit := learnedFit(u.head.p.ID, u.head.model, task, now)
	sQ := clamp01(fitScore(u.profile, task, targetTier, goal, difficulty) + fit)
	sS, _, _ := speedGuess(&u.head, now)
	sC := costScore(u)
	sH, _, _, _, _ := dynamicHealth(u.head.p.ID, u.head.model, now)

	bCache := 0.0
	if allowCache && warmKey != "" && u.key == warmKey && u.awake && sH >= 0.40 && (!u.hasAllow || u.usedPct < routes.UsedShare) {
		vCache := clamp01(float64(warmTokens) / 50000.0)
		if vCache < 0.25 {
			vCache = 0.25
		}
		bCache = w.hCache * vCache
	}
	total := w.wQ*sQ + w.wS*sS + w.wC*sC + w.wH*sH + bCache
	if floor != "" && provider.TierRank(u.profile.Tier) < provider.TierRank(floor) {
		total -= 1.0
	}
	if !u.awake {
		total -= 2.0
	}
	if loopedPenalty {
		total -= 0.45
	}
	return DynamicCandidate{
		Model:   u.label,
		Tier:    u.profile.Tier,
		Total:   total,
		Quality: sQ,
		Speed:   sS,
		Cost:    sC,
		Health:  sH,
		Cache:   bCache,
		Learned: fit,
	}
}

func mapDifficultyToTierAndEffort(diff float64, task, goal string) (tier, effort string) {
	switch {
	case diff < 0.8:
		effort = "low"
		switch goal {
		case provider.DynamicGoalQuality:
			if task == dynTaskQA {
				tier = provider.DynamicTierFast
			} else {
				tier = provider.DynamicTierWorkhorse
			}
		default:
			tier = provider.DynamicTierFast
		}
	case diff < 1.8:
		effort = "medium"
		switch goal {
		case provider.DynamicGoalQuality:
			if task == dynTaskDebug || task == dynTaskArchitecture {
				tier = provider.DynamicTierFrontier
			} else {
				tier = provider.DynamicTierWorkhorse
			}
		case provider.DynamicGoalSaver:
			if diff >= 1.3 {
				tier = provider.DynamicTierWorkhorse
			} else {
				tier = provider.DynamicTierFast
			}
		case provider.DynamicGoalSpeed:
			if diff >= 1.4 {
				tier = provider.DynamicTierWorkhorse
			} else {
				tier = provider.DynamicTierFast
			}
		default:
			tier = provider.DynamicTierWorkhorse
		}
	case diff < 2.5:
		effort = "high"
		switch goal {
		case provider.DynamicGoalSaver:
			if task == dynTaskArchitecture || task == dynTaskDebug {
				tier = provider.DynamicTierFrontier
			} else {
				tier = provider.DynamicTierWorkhorse
			}
		case provider.DynamicGoalSpeed:
			tier = provider.DynamicTierWorkhorse
		default:
			tier = provider.DynamicTierFrontier
		}
	default:
		effort = "xhigh"
		tier = provider.DynamicTierFrontier
	}
	if goal == provider.DynamicGoalSpeed && effort == "xhigh" && diff < 2.8 {
		effort = "high"
	}
	return tier, effort
}

func bumpTier(tier string) string {
	switch tier {
	case provider.DynamicTierFast:
		return provider.DynamicTierWorkhorse
	case provider.DynamicTierWorkhorse, provider.DynamicTierFrontier:
		return provider.DynamicTierFrontier
	default:
		return provider.DynamicTierWorkhorse
	}
}

func bumpEffort(effort string) string {
	switch effort {
	case "", "low":
		return "medium"
	case "medium":
		return "high"
	case "high", "xhigh", "max":
		return "xhigh"
	default:
		return "high"
	}
}

func maxTier(a, b string) string {
	if provider.TierRank(b) > provider.TierRank(a) {
		return b
	}
	return a
}

// dynamicCacheState reads prompt-cache warmth for the current conversation from
// affinity's stick (supporting both 5m cacheCold and Anthropic 1h hourCache).
func dynamicCacheState(stuck string, units []dynamicUnit, g provider.Group, now time.Time) (warmUnitKey string, warmTokens int) {
	if g.Affinity == provider.AffinityOff || g.Affinity == provider.AffinityTurn {
		return "", 0
	}
	sticks.Lock()
	st, ok := stickOf(stuck)
	sticks.Unlock()
	if !ok || st.model == "" {
		return "", 0
	}
	warm := false
	tokens := max(st.cacheRead, st.cacheWrite)
	if st.hour.warm(now) {
		warm = true
		tokens = max(tokens, st.hour.tokens)
	} else if tokens >= cacheWorth && now.Sub(st.at) <= cacheCold {
		warm = true
	}
	if !warm {
		return "", 0
	}
	// Map stick's (who, model, effort) back to one of the active scoring units.
	for _, u := range units {
		for _, idx := range u.idxs {
			// Checked against unit's head/member provider+model via unit matching below.
			_ = idx
		}
		if u.head.model == st.model && (st.who == "" || strings.HasPrefix(st.who, u.providerID) || u.head.who() == st.who) {
			return u.key, tokens
		}
	}
	return "", 0
}

// reorderByUnits reorders cands & pl.order so units appear in the given order,
// preserving each unit's internal account/key ordering.
func reorderByUnits(units []dynamicUnit, orderIdx []int, cs []candidate, pl planned) ([]candidate, planned) {
	outC := make([]candidate, 0, len(cs))
	outW := make([]Weighed, 0, len(pl.order))
	used := make([]bool, len(cs))
	for _, ui := range orderIdx {
		for _, ci := range units[ui].idxs {
			if ci < len(cs) && !used[ci] {
				used[ci] = true
				outC = append(outC, cs[ci])
				if ci < len(pl.order) {
					outW = append(outW, pl.order[ci])
				}
			}
		}
	}
	// Append any candidates not covered by a unit (defensive invariant: never drop candidates).
	for i := range cs {
		if !used[i] {
			outC = append(outC, cs[i])
			if i < len(pl.order) {
				outW = append(outW, pl.order[i])
			}
		}
	}
	pl.order = outW
	return outC, pl
}

// dynamicResult is the output of Server.planDynamic.
type dynamicResult struct {
	cands      []candidate
	pl         planned
	effort     string
	wanted     string
	sentAway   bool
	decision   *DynamicDecision
	sessionKey string
	pickedUnit string
}

// planDynamic executes the Fast Loop for a Dynamic routing group after hard
// capability/security filters (key limits, sealed tasks, images, roomy).
func (s *Server) planDynamic(
	ctx context.Context,
	g provider.Group,
	ms []provider.Member,
	req *Request,
	in http.Header,
	kind string,
	compacts bool,
	stuck string,
	aff *Affinity,
	cands []candidate,
	pl planned,
	noAsk bool,
) dynamicResult {
	res := dynamicResult{cands: cands, pl: pl}
	if len(cands) == 0 {
		return res
	}
	now := dynamicClock()
	learned.look()
	speeds.look()
	goal := g.Dynamic.EffectiveGoal()
	floor := g.Dynamic.EffectiveFloor()
	set := settings.Ref()
	entries := entryIndex()
	units := groupDynamicUnits(g, cands, pl.order, entries, set, now)
	if len(units) == 0 {
		return res
	}

	// Respect Strict affinity once the conversation has an established account.
	if aff != nil && aff.Why == "strict" && aff.Kept {
		u := units[0]
		res.decision = &DynamicDecision{
			Goal:        goal,
			Floor:       floor,
			Phase:       "strict",
			PickedTier:  u.profile.Tier,
			PickedModel: u.label,
		}
		return res
	}

	turn, within := 0, false
	if req != nil {
		turn, within = turnIn(req)
	}
	sKey := ""
	if req != nil {
		sKey = ruleKey(g, in, req)
	} else {
		sKey = provider.GroupPrefix + g.ID + "|" + conversationID(in, nil)
	}

	prev, hadPrev := dynamicSessionOf(sKey)
	if hadPrev && now.Sub(prev.at) > stickKeep {
		hadPrev = false
		prev = dynamicSession{}
	}

	// 1. Offload compaction / side calls / lightweight subagents (0ms, no classifier).
	isCompact := compacts || (req != nil && compacting(req))
	isSide := isDynamicSideKind(kind)
	isLightSub := req != nil && req.subagent && !hasRequestImage(req) && estimate(req) < 16_000
	if g.Dynamic.Offloads() && (isCompact || isSide || isLightSub) {
		phase := "offload_side"
		if isCompact {
			phase = "offload_compact"
		} else if isLightSub {
			phase = "offload_subagent"
		}
		orderIdx, scored := rankDynamicUnits(units, provider.DynamicTierFast, "", goal, dynTaskQA, 0.2, "", 0, false, "", now)
		win := units[orderIdx[0]]
		res.cands, res.pl = reorderByUnits(units, orderIdx, cands, pl)
		res.sentAway = true
		if req != nil && !req.ThinkOff && (req.Thinking || req.Effort != "") {
			res.effort = "low"
		}
		res.pickedUnit = win.key
		res.decision = &DynamicDecision{
			Goal:         goal,
			Floor:        floor,
			Phase:        phase,
			TargetTier:   provider.DynamicTierFast,
			PickedTier:   win.profile.Tier,
			PickedModel:  win.label,
			PickedEffort: res.effort,
			Top:          topDynamicCandidates(scored, 3),
		}
		if aff != nil && aff.Kept && win.head.model != "" && !strings.Contains(aff.Last, win.head.p.ID) {
			aff.Kept, aff.Why = false, "dynamic"
		}
		return res
	}

	// How a side call goes says nothing of the turn it came between: a
	// compaction that went well would hide that the turn before it looped.
	res.sessionKey = sKey

	// 2. Within-turn lock: keep the model & effort chosen at turn start unless
	//    it was removed by roomy (outgrown context) or rests while another
	//    doesn't.
	if within && hadPrev && prev.unitKey != "" {
		if ui := slices.IndexFunc(units, func(u dynamicUnit) bool { return u.key == prev.unitKey }); ui >= 0 {
			// Put locked unit first, remaining by current score for failover.
			orderIdx, scored := rankDynamicUnits(units, maxTier(prev.tier, floor), floor, goal, prev.task, prev.difficulty, prev.unitKey, 50000, true, "", now)
			kept := true
			if !units[ui].awake {
				if si := turnStandIn(units, orderIdx, prev); si >= 0 {
					kept = units[si].answered(prev)
					ui = si
					relockDynamicSession(sKey, prev, units[ui])
				}
			}
			orderIdx = moveToFront(orderIdx, ui)
			res.cands, res.pl = reorderByUnits(units, orderIdx, cands, pl)
			if req != nil && !req.ThinkOff && (req.Thinking || req.Effort != "") {
				res.effort, res.wanted = prev.effort, prev.wanted
			}
			res.pickedUnit = units[ui].key
			res.decision = &DynamicDecision{
				Goal:         goal,
				Floor:        floor,
				Phase:        "within_turn",
				Task:         prev.task,
				Difficulty:   prev.difficulty,
				TargetTier:   prev.tier,
				PickedTier:   units[ui].profile.Tier,
				PickedModel:  units[ui].label,
				PickedEffort: res.effort,
				CacheKept:    kept,
				Top:          topDynamicCandidates(scored, 3),
			}
			return res
		}
		// Locked model no longer in eligible candidates (e.g. outgrown context window).
		targetTier := maxTier(prev.tier, floor)
		if targetTier == "" {
			targetTier = provider.DynamicTierWorkhorse
		}
		orderIdx, scored := rankDynamicUnits(units, targetTier, floor, goal, prev.task, max(prev.difficulty, 1.8), "", 0, false, "", now)
		win := units[orderIdx[0]]
		res.cands, res.pl = reorderByUnits(units, orderIdx, cands, pl)
		if req != nil && !req.ThinkOff && (req.Thinking || req.Effort != "") {
			res.effort = cmp.Or(prev.effort, "medium")
		}
		res.pickedUnit = win.key
		res.decision = &DynamicDecision{
			Goal:         goal,
			Floor:        floor,
			Phase:        "outgrown",
			Task:         prev.task,
			Difficulty:   prev.difficulty,
			TargetTier:   targetTier,
			PickedTier:   win.profile.Tier,
			PickedModel:  win.label,
			PickedEffort: res.effort,
			Escalated:    true,
			EscalateWhy:  "outgrown",
			Top:          topDynamicCandidates(scored, 3),
		}
		saveDynamicSession(sKey, dynamicSession{
			turn: turn, unitKey: win.key, modelLabel: win.label, tier: win.profile.Tier,
			effort: res.effort, task: prev.task, difficulty: prev.difficulty, at: now,
		})
		if aff != nil && aff.Kept {
			aff.Kept, aff.Why = false, "dynamic"
		}
		return res
	}

	// 3. New main turn: run semantic classifier (Jev / Chat) with prior context.
	var text string
	var bPrev before
	if req != nil {
		text = userText(req)
		bPrev.Task = openingTask(req)
		bPrev.User, bPrev.Reply = turnBefore(req)
		bPrev.Tools, _ = priorTools(req)
		bPrev.Images = saidImages(req)
		if g.ClassifyImage && bPrev.Images > 0 {
			bPrev.Thumb = saidThumb(req)
		}
	}
	pCtx := dynamicPrevContext{
		Task:        prev.task,
		Difficulty:  prev.difficulty,
		LastOutcome: prev.lastOutcome,
		Before:      bPrev,
	}
	verdict := s.classifyDynamic(ctx, g, ms, req, pCtx, text, noAsk)
	if hadPrev {
		judgeLast(prev, turn, verdict, now)
	}

	targetTier, targetEffort := mapDifficultyToTierAndEffort(verdict.Difficulty, verdict.Task, goal)

	// Auto-escalation on stuck loops, classifier dissatisfaction, or abort-retry.
	escalated, escWhy := false, ""
	avoidUnit := ""
	if g.Dynamic.Escalates() {
		switch {
		case hadPrev && prev.lastOutcome == "loop":
			targetTier = bumpTier(maxTier(targetTier, prev.tier))
			targetEffort = bumpEffort(targetEffort)
			escalated, escWhy = true, "loop"
			avoidUnit = prev.loopedUnit
		case hadPrev && verdict.Escalate >= 0.70:
			targetTier = bumpTier(maxTier(targetTier, prev.tier))
			targetEffort = bumpEffort(targetEffort)
			escalated, escWhy = true, "classifier"
		case hadPrev && prev.lastOutcome == "aborted" && verdict.Escalate >= 0.50:
			targetTier = bumpTier(maxTier(targetTier, prev.tier))
			targetEffort = bumpEffort(targetEffort)
			escalated, escWhy = true, "retry"
		}
	}

	// Enforce Floor guardrail on main turns.
	if floor != "" {
		targetTier = maxTier(targetTier, floor)
	}

	// Prompt-cache-aware hysteresis.
	warmKey, warmTokens := dynamicCacheState(stuck, units, g, now)
	allowCache := warmKey != ""
	if allowCache {
		if ui := slices.IndexFunc(units, func(u dynamicUnit) bool { return u.key == warmKey }); ui >= 0 {
			warmTier := units[ui].profile.Tier
			// Never let stale cache trap an escalated turn or violate Floor.
			if escalated && provider.TierRank(warmTier) < provider.TierRank(targetTier) {
				allowCache = false
			}
			if floor != "" && provider.TierRank(warmTier) < provider.TierRank(floor) {
				allowCache = false
			}
			if avoidUnit != "" && warmKey == avoidUnit {
				allowCache = false
			}
		} else {
			allowCache = false
		}
	}

	// A model that took the turn before to be timed keeps the conversation
	// only if what was measured makes it the pick: its cache, made in that
	// one turn, doesn't hold it there.
	cacheCounts := allowCache && !(hadPrev && prev.probed && prev.unitKey == warmKey)
	orderIdx, scored := rankDynamicUnits(units, targetTier, floor, goal, verdict.Task, verdict.Difficulty, warmKey, warmTokens, cacheCounts, avoidUnit, now)
	win := units[orderIdx[0]]
	cacheKept := allowCache && win.key == warmKey

	// Provider diversity on failover: if #2 is the same provider as #1 and a
	// close alternative from another provider exists, boost diversity slightly.
	if len(orderIdx) > 2 {
		bestOther := -1
		bestOtherScore := -1e9
		secondScore := scored[1].Total
		for k := 2; k < len(orderIdx); k++ {
			u := units[orderIdx[k]]
			if u.awake && u.providerID != win.providerID && scored[k].Total+0.08 >= secondScore {
				if scored[k].Total > bestOtherScore {
					bestOther, bestOtherScore = k, scored[k].Total
				}
			}
		}
		if bestOther > 1 && units[orderIdx[1]].providerID == win.providerID {
			idx := orderIdx[bestOther]
			sc := scored[bestOther]
			orderIdx = slices.Delete(orderIdx, bestOther, bestOther+1)
			orderIdx = slices.Insert(orderIdx, 1, idx)
			scored = slices.Delete(scored, bestOther, bestOther+1)
			scored = slices.Insert(scored, 1, sc)
		}
	}

	probe := false
	if !cacheKept && !escalated && req != nil && req.Stream && cands[0].size <= probeBytes {
		if k := dynamicProbe(g.ID, units, orderIdx, scored, weightsForGoal(goal).wS, floor, now); k > 0 {
			// the one it takes the turn from is next, should it fail
			probe, win = true, units[orderIdx[k]]
			sc := scored[k]
			orderIdx = moveToFront(orderIdx, orderIdx[k])
			scored = slices.Insert(slices.Delete(scored, k, k+1), 0, sc)
		}
	}

	res.cands, res.pl = reorderByUnits(units, orderIdx, cands, pl)
	if req != nil && !req.ThinkOff && (req.Thinking || req.Effort != "") {
		res.effort = targetEffort
		// Preserve warm cache on vendors that don't support cache-safe effort downgrades.
		if cacheKept && hadPrev && prev.effort != "" && dynEffortRank(prev.effort) > dynEffortRank(targetEffort) && !takesEffortUpdates(win.head.p, win.head.model) {
			res.wanted = targetEffort
			res.effort = prev.effort
		}
	}

	if aff != nil && aff.Kept && !cacheKept {
		aff.Kept, aff.Why = false, "dynamic"
	}

	res.pickedUnit = win.key
	res.decision = &DynamicDecision{
		Goal:               goal,
		Floor:              floor,
		Phase:              "main",
		Task:               verdict.Task,
		Difficulty:         math.Round(verdict.Difficulty*100) / 100,
		TargetTier:         targetTier,
		PickedTier:         win.profile.Tier,
		PickedModel:        win.label,
		PickedEffort:       res.effort,
		Escalated:          escalated,
		EscalateWhy:        escWhy,
		CacheKept:          cacheKept,
		CacheTokens:        warmTokens,
		Probe:              probe,
		ClassifierBy:       verdict.Model,
		ClassifierVia:      verdict.Via,
		ClassifierMs:       verdict.Ms,
		ClassifierCached:   verdict.Cached,
		ClassifierFallback: verdict.Fallback,
		ClassifierError:    verdict.Error,
		Top:                topDynamicCandidates(scored, 3),
	}

	saveDynamicSession(sKey, dynamicSession{
		turn:       turn,
		unitKey:    win.key,
		modelLabel: win.label,
		tier:       win.profile.Tier,
		effort:     res.effort,
		wanted:     res.wanted,
		task:       verdict.Task,
		difficulty: verdict.Difficulty,
		probed:     probe,
		at:         now,
	})
	return res
}

func rankDynamicUnits(units []dynamicUnit, targetTier, floor, goal, task string, difficulty float64, warmKey string, warmTokens int, allowCache bool, avoidUnit string, now time.Time) ([]int, []DynamicCandidate) {
	type pair struct {
		idx int
		sc  DynamicCandidate
	}
	ps := make([]pair, len(units))
	for i, u := range units {
		sc := scoreDynamicUnit(u, targetTier, floor, goal, task, difficulty, warmKey, warmTokens, allowCache, avoidUnit != "" && u.key == avoidUnit, now)
		ps[i] = pair{idx: i, sc: sc}
	}
	slices.SortStableFunc(ps, func(a, b pair) int {
		return cmp.Compare(b.sc.Total, a.sc.Total)
	})
	order := make([]int, len(ps))
	scored := make([]DynamicCandidate, len(ps))
	for i, p := range ps {
		order[i] = p.idx
		scored[i] = roundCandidate(p.sc)
	}
	return order, scored
}

func roundCandidate(c DynamicCandidate) DynamicCandidate {
	round3 := func(v float64) float64 { return math.Round(v*1000) / 1000 }
	c.Total = round3(c.Total)
	c.Quality = round3(c.Quality)
	c.Speed = round3(c.Speed)
	c.Cost = round3(c.Cost)
	c.Health = round3(c.Health)
	c.Cache = round3(c.Cache)
	c.Learned = round3(c.Learned)
	return c
}

func topDynamicCandidates(scored []DynamicCandidate, n int) []DynamicCandidate {
	if len(scored) == 0 {
		return nil
	}
	if len(scored) > n {
		scored = scored[:n]
	}
	return slices.Clone(scored)
}

func moveToFront(order []int, want int) []int {
	i := slices.Index(order, want)
	if i <= 0 {
		return order
	}
	out := make([]int, 0, len(order))
	out = append(out, want)
	out = append(out, order[:i]...)
	out = append(out, order[i+1:]...)
	return out
}

func dynamicSessionOf(key string) (dynamicSession, bool) {
	dynSessions.Lock()
	defer dynSessions.Unlock()
	s, ok := dynSessions.m[key]
	return s, ok
}

func saveDynamicSession(key string, s dynamicSession) {
	if key == "" {
		return
	}
	dynSessions.Lock()
	defer dynSessions.Unlock()
	if len(dynSessions.m) >= dynSessionsMax {
		now := dynamicClock()
		for k, v := range dynSessions.m {
			if now.Sub(v.at) > stickKeep {
				delete(dynSessions.m, k)
			}
		}
		if len(dynSessions.m) >= dynSessionsMax {
			var oldestK string
			var oldestT time.Time
			for k, v := range dynSessions.m {
				if oldestK == "" || v.at.Before(oldestT) {
					oldestK, oldestT = k, v.at
				}
			}
			delete(dynSessions.m, oldestK)
		}
	}
	dynSessions.m[key] = s
}

// answered says u is the model that served the session last, and did answer.
func (u dynamicUnit) answered(s dynamicSession) bool {
	return s.lastOutcome == "ok" && s.byModel != "" && slices.ContainsFunc(u.served, func(m [2]string) bool { return m == [2]string{s.byProvider, s.byModel} })
}

// turnStandIn is the unit that has the rest of a turn whose own model rests (out
// of credit, rate limited): the one that answered in its place, which has the
// turn's cache, else the first of order that takes requests. Kept first, the
// resting one was asked, and refused, again on every step of the turn: an
// AiHubMix account out of credit three times in fourteen seconds. -1 when
// every unit rests.
func turnStandIn(units []dynamicUnit, order []int, s dynamicSession) int {
	first := -1
	for _, i := range order {
		switch {
		case !units[i].awake:
		case units[i].answered(s):
			return i
		case first < 0:
			first = i
		}
	}
	return first
}

// relockDynamicSession gives the rest of the turn was is in to u, so that it
// doesn't go back and forth as the rest of was's model ends. The tier, effort
// and task the turn was judged to need stay its own. A turn begun since was
// was read has its own pick, which is left alone.
func relockDynamicSession(key string, was dynamicSession, u dynamicUnit) {
	dynSessions.Lock()
	defer dynSessions.Unlock()
	if s, ok := dynSessions.m[key]; ok && s.turn == was.turn && s.unitKey == was.unitKey {
		s.unitKey, s.modelLabel, s.probed = u.key, u.label, false
		dynSessions.m[key] = s
	}
}

// noteDynamicSessionOutcome records whether a Dynamic turn completed cleanly,
// looped, was aborted, or errored so the next turn can auto-escalate, and
// which model it was that did.
func noteDynamicSessionOutcome(key, unitKey, providerID, model, fail string, status int, millis int64) {
	if key == "" {
		return
	}
	dynSessions.Lock()
	defer dynSessions.Unlock()
	s, ok := dynSessions.m[key]
	if !ok {
		return
	}
	s.byProvider, s.byModel = providerID, model
	switch {
	case fail == failLoop:
		s.lastOutcome = "loop"
		s.loopedUnit = unitKey
	case fail == failCanceled && millis > 3000:
		s.lastOutcome = "aborted"
	case status >= 500 || (status >= 400 && !isClientFault(status, fail)):
		s.lastOutcome = "error"
	case status > 0 && status < 400 && fail == "":
		s.lastOutcome = "ok"
		s.loopedUnit = ""
	}
	dynSessions.m[key] = s
}

func isDynamicSideKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "title", "titles", "description", "descriptions", "prediction", "predictions", "warmup", "topic", "summary", "codex-title", "codex-description", "codex-prediction":
		return true
	}
	return false
}

func hasRequestImage(req *Request) bool {
	if req == nil {
		return false
	}
	for _, m := range req.Messages {
		for _, p := range m.Parts {
			if p.Kind == Image {
				return true
			}
		}
	}
	return false
}

func dynEffortRank(e string) int {
	return slices.Index(provider.Efforts, strings.ToLower(strings.TrimSpace(e)))
}
